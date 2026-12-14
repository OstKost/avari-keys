package client

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
)

var (
	defaultTransport = &http.Transport{
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 20,
		IdleConnTimeout:     90 * time.Second,
	}
	sharedHTTPClient = &http.Client{
		Timeout:       35 * time.Second,
		Transport:     defaultTransport,
		CheckRedirect: rejectRedirect,
	}
)

// SlaveClient communicates with a remote or local Slave API instance.
type SlaveClient struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
	backup     *SlaveClient
}

// NewSlaveClient creates a new SlaveClient.
func NewSlaveClient(baseURL, apiKey string) *SlaveClient {
	baseURL = strings.TrimRight(baseURL, "/")
	c := &SlaveClient{
		baseURL:    baseURL,
		apiKey:     apiKey,
		httpClient: sharedHTTPClient,
	}
	if routes := configuredRoutes.Load(); routes != nil {
		if route, ok := (*routes)[baseURL]; ok {
			c.httpClient = route.primary
			if route.backupURL != "" {
				c.backup = &SlaveClient{baseURL: route.backupURL, apiKey: apiKey, httpClient: route.backup}
			}
		}
	}
	return c
}

func executeWithFallback[T any](c *SlaveClient, ctx context.Context, customTimeout time.Duration, op func(target *SlaveClient, reqCtx context.Context) (T, error)) (T, error) {
	if c.backup == nil {
		return op(c, ctx)
	}

	timeout := customTimeout
	if timeout <= 0 {
		timeout = sharedHTTPClient.Timeout
	}
	if d, ok := ctx.Deadline(); ok {
		if remaining := time.Until(d); remaining < timeout {
			timeout = remaining
		}
	}
	ctxWithTimeout, finish := context.WithTimeout(ctx, timeout)
	defer finish()

	deadline, _ := ctxWithTimeout.Deadline()
	budget := time.Until(deadline)
	primaryCtx, cancel := context.WithTimeout(ctxWithTimeout, budget/2)
	result, err := op(c, primaryCtx)
	cancel()

	if ctxWithTimeout.Err() == nil && isTransportFailure(err) {
		return op(c.backup, ctxWithTimeout)
	}
	return result, err
}

func isTransportFailure(err error) bool {
	if err == nil {
		return false
	}
	if HealthFailureCategory(err) == "tls" {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	var netOpErr *net.OpError
	if errors.As(err, &netOpErr) {
		return true
	}
	return false
}

type healthStatusError int

func (e healthStatusError) Error() string {
	return fmt.Sprintf("slave health check returned status %d", e)
}

type responseStatusError struct {
	code    int
	message string
}

func (e responseStatusError) Error() string { return e.message }
func (e responseStatusError) Unwrap() error { return healthStatusError(e.code) }

// ResponseStatus returns the HTTP status when Slave rejected a request.
func ResponseStatus(err error) int {
	var status healthStatusError
	if errors.As(err, &status) {
		return int(status)
	}
	return 0
}

// HealthFailureCategory returns a safe, address-free reason suitable for API responses.
func HealthFailureCategory(err error) string {
	if err == nil {
		return ""
	}
	var verify *tls.CertificateVerificationError
	var unknown x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	var alert tls.AlertError
	var record tls.RecordHeaderError
	if errors.As(err, &verify) || errors.As(err, &unknown) || errors.As(err, &hostname) || errors.As(err, &invalid) || errors.As(err, &alert) || errors.As(err, &record) {
		return "tls"
	}
	var status healthStatusError
	if errors.As(err, &status) {
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			return "authorization"
		}
		return "http"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		if netErr.Timeout() {
			return "timeout"
		}
		return "network"
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return "network"
	}
	return "invalid_response"
}

// CheckHealth verifies connection to the Slave API node.
func (c *SlaveClient) CheckHealth(ctx context.Context) (*models.HealthResponse, error) {
	return executeWithFallback(c, ctx, 0, func(target *SlaveClient, reqCtx context.Context) (*models.HealthResponse, error) {
		health, err := target.checkHealth(reqCtx)
		if err == nil && target == c.backup {
			health.ViaBackup = true
		}
		return health, err
	})
}

func (c *SlaveClient) checkHealth(ctx context.Context) (*models.HealthResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/health", nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("X-API-Key", c.apiKey)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, healthStatusError(resp.StatusCode)
	}

	var res models.HealthResponse
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	res.ViaBackup = false
	if res.VlessAvailable {
		res.VlessReason = ""
	} else if res.VlessReason != "" {
		res.VlessReason = res.VlessReason.Safe()
	}
	return &res, nil
}

// CreateClient requests the Slave to create a new client config.
func (c *SlaveClient) CreateClient(ctx context.Context, clientName string, psk bool, protocol ...string) (*models.ClientResponse, error) {
	return c.createClient(ctx, clientName, psk, protocol...)
}

func (c *SlaveClient) createClient(ctx context.Context, clientName string, psk bool, protocol ...string) (*models.ClientResponse, error) {
	proto := "awg"
	if len(protocol) > 0 && protocol[0] != "" {
		proto = protocol[0]
	}
	body, err := json.Marshal(models.ClientCreateRequest{
		Name:     clientName,
		PSK:      psk,
		Protocol: proto,
	})
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/clients", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		var errResp map[string]string
		_ = json.NewDecoder(resp.Body).Decode(&errResp)
		return nil, responseStatusError{
			code: resp.StatusCode, message: fmt.Sprintf("slave create client failed with status %d: %s", resp.StatusCode, errResp["error"]),
		}
	}

	var res models.ClientResponse
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	return &res, nil
}

// GetClient retrieves the config and QR code for an existing client from Slave.
func (c *SlaveClient) GetClient(ctx context.Context, clientName string, protocol ...string) (*models.ClientResponse, error) {
	return executeWithFallback(c, ctx, 0, func(target *SlaveClient, reqCtx context.Context) (*models.ClientResponse, error) {
		return target.getClient(reqCtx, clientName, protocol...)
	})
}

func (c *SlaveClient) getClient(ctx context.Context, clientName string, protocol ...string) (*models.ClientResponse, error) {
	url := fmt.Sprintf("%s/api/v1/clients/%s", c.baseURL, clientName)
	if len(protocol) > 0 && protocol[0] != "" {
		url += fmt.Sprintf("?protocol=%s", protocol[0])
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-API-Key", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errResp map[string]string
		_ = json.NewDecoder(resp.Body).Decode(&errResp)
		return nil, fmt.Errorf("slave get client failed with status %d: %s", resp.StatusCode, errResp["error"])
	}

	var res models.ClientResponse
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	return &res, nil
}

// DeleteClient requests the Slave to delete a client config.
func (c *SlaveClient) DeleteClient(ctx context.Context, clientName string, protocol ...string) error {
	return c.deleteClient(ctx, clientName, protocol...)
}

func (c *SlaveClient) deleteClient(ctx context.Context, clientName string, protocol ...string) error {
	suffix := ""
	if len(protocol) > 0 && protocol[0] == "vless" {
		health, err := c.CheckHealth(ctx)
		if err != nil || !health.VlessAvailable {
			return fmt.Errorf("VLESS unavailable")
		}
		suffix = "?protocol=vless"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, fmt.Sprintf("%s/api/v1/clients/%s", c.baseURL, clientName)+suffix, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if suffix != "" && (resp.StatusCode != http.StatusOK || resp.Header.Get("X-Avari-Protocol") != "vless") {
		return fmt.Errorf("VLESS revocation not confirmed")
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNotFound {
		var errResp map[string]string
		_ = json.NewDecoder(resp.Body).Decode(&errResp)
		return fmt.Errorf("slave delete client failed with status %d: %s", resp.StatusCode, errResp["error"])
	}
	return nil
}

// GetStats fetches statistical information from the node.
func (c *SlaveClient) GetStats(ctx context.Context) (*models.StatsSummaryResponse, error) {
	return executeWithFallback(c, ctx, 0, func(target *SlaveClient, reqCtx context.Context) (*models.StatsSummaryResponse, error) {
		return target.getStats(reqCtx)
	})
}

func (c *SlaveClient) getStats(ctx context.Context) (*models.StatsSummaryResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v1/stats", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-API-Key", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errResp map[string]string
		_ = json.NewDecoder(resp.Body).Decode(&errResp)
		return nil, responseStatusError{resp.StatusCode, fmt.Sprintf("slave stats failed with status %d: %s", resp.StatusCode, errResp["error"])}
	}

	var res models.StatsSummaryResponse
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	return &res, nil
}

// Restart requests the Slave to restart the AmneziaWG service.
func (c *SlaveClient) Restart(ctx context.Context) error {
	return c.restart(ctx)
}

func (c *SlaveClient) restart(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/restart", nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errResp map[string]string
		_ = json.NewDecoder(resp.Body).Decode(&errResp)
		return fmt.Errorf("slave restart failed with status %d: %s", resp.StatusCode, errResp["error"])
	}
	return nil
}

// Backup requests the Slave to create and return a backup archive.
func (c *SlaveClient) Backup(ctx context.Context) (*models.BackupResponse, error) {
	return executeWithFallback(c, ctx, 0, func(target *SlaveClient, reqCtx context.Context) (*models.BackupResponse, error) {
		return target.doBackup(reqCtx)
	})
}

func (c *SlaveClient) doBackup(ctx context.Context) (*models.BackupResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v1/backup", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-API-Key", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errResp map[string]string
		_ = json.NewDecoder(resp.Body).Decode(&errResp)
		return nil, fmt.Errorf("slave backup failed with status %d: %s", resp.StatusCode, errResp["error"])
	}

	var res models.BackupResponse
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	return &res, nil
}

// Restore sends a backup archive to the Slave to restore configurations.
func (c *SlaveClient) Restore(ctx context.Context, backupData string) error {
	return c.restore(ctx, backupData)
}

func (c *SlaveClient) restore(ctx context.Context, backupData string) error {
	body, err := json.Marshal(models.RestoreNodeRequest{BackupData: backupData})
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/restore", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errResp map[string]string
		_ = json.NewDecoder(resp.Body).Decode(&errResp)
		return fmt.Errorf("slave restore failed with status %d: %s", resp.StatusCode, errResp["error"])
	}
	return nil
}

// GetCascadeEgress retrieves the active and available egress interfaces for a cascade node.
func (c *SlaveClient) GetCascadeEgress(ctx context.Context) (*models.EgressStatusResponse, error) {
	return executeWithFallback(c, ctx, 0, func(target *SlaveClient, reqCtx context.Context) (*models.EgressStatusResponse, error) {
		return target.getCascadeEgress(reqCtx)
	})
}

func (c *SlaveClient) getCascadeEgress(ctx context.Context) (*models.EgressStatusResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v1/cascade/egress", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-API-Key", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errResp map[string]string
		_ = json.NewDecoder(resp.Body).Decode(&errResp)
		return nil, responseStatusError{resp.StatusCode, fmt.Sprintf("slave get cascade egress failed with status %d: %s", resp.StatusCode, errResp["error"])}
	}

	var res models.EgressStatusResponse
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	return &res, nil
}

// SwitchCascadeEgress requests the Slave to switch active egress interface (e.g. 'awg1' or 'awg3').
func (c *SlaveClient) SwitchCascadeEgress(ctx context.Context, devName string) error {
	return c.switchCascadeEgress(ctx, devName)
}

func (c *SlaveClient) switchCascadeEgress(ctx context.Context, devName string) error {
	body, err := json.Marshal(models.SwitchEgressRequest{Interface: devName})
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/cascade/egress", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", c.apiKey)

	switchClient := *c.httpClient
	switchClient.Timeout = 45 * time.Second
	resp, err := switchClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errResp map[string]string
		_ = json.NewDecoder(resp.Body).Decode(&errResp)
		return fmt.Errorf("slave switch cascade egress failed with status %d: %s", resp.StatusCode, errResp["error"])
	}
	return nil
}

// RestartCascadeEgress requests the Slave to restart a stalled/frozen egress interface (e.g. 'awg1').
func (c *SlaveClient) RestartCascadeEgress(ctx context.Context, devName string) error {
	return c.restartCascadeEgress(ctx, devName)
}

func (c *SlaveClient) restartCascadeEgress(ctx context.Context, devName string) error {
	body, err := json.Marshal(models.SwitchEgressRequest{Interface: devName})
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/cascade/egress/restart", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", c.apiKey)

	restartClient := *c.httpClient
	restartClient.Timeout = 45 * time.Second
	resp, err := restartClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errResp map[string]string
		_ = json.NewDecoder(resp.Body).Decode(&errResp)
		return fmt.Errorf("slave restart cascade egress failed with status %d: %s", resp.StatusCode, errResp["error"])
	}
	return nil
}

// NetworkProbes returns only the configured and cached probes from the gateway.
func (c *SlaveClient) NetworkProbes(ctx context.Context) ([]models.NetworkProbe, error) {
	return executeWithFallback(c, ctx, 0, func(target *SlaveClient, reqCtx context.Context) ([]models.NetworkProbe, error) {
		return target.networkProbes(reqCtx)
	})
}

func (c *SlaveClient) networkProbes(ctx context.Context) ([]models.NetworkProbe, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v1/network/probes", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-API-Key", c.apiKey)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("gateway probes returned %d", resp.StatusCode)
	}
	var result []models.NetworkProbe
	if err = json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	return result, nil
}

// ApplyFirewall requests the Slave to apply (or clear) the torrent traffic filter mode.
func (c *SlaveClient) ApplyFirewall(ctx context.Context, mode models.TrafficPolicy) error {
	return c.applyFirewall(ctx, mode)
}

func (c *SlaveClient) applyFirewall(ctx context.Context, mode models.TrafficPolicy) error {
	body, err := json.Marshal(models.TrafficPolicyRequest{Mode: mode})
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/firewall", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errResp map[string]string
		_ = json.NewDecoder(resp.Body).Decode(&errResp)
		return fmt.Errorf("slave apply firewall failed with status %d: %s", resp.StatusCode, errResp["error"])
	}
	return nil
}

// ApplyFirewallBlocklist pushes the torrent domain blocklist to the Slave.
func (c *SlaveClient) ApplyFirewallBlocklist(ctx context.Context, domains []string) error {
	return c.applyFirewallBlocklist(ctx, domains)
}

func (c *SlaveClient) applyFirewallBlocklist(ctx context.Context, domains []string) error {
	body, err := json.Marshal(models.TorrentBlocklistApplyRequest{Domains: domains})
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/firewall/blocklist", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errResp map[string]string
		_ = json.NewDecoder(resp.Body).Decode(&errResp)
		return fmt.Errorf("slave apply firewall blocklist failed with status %d: %s", resp.StatusCode, errResp["error"])
	}
	return nil
}

// GetFirewallStatus fetches the local firewall state from the Slave.
func (c *SlaveClient) GetFirewallStatus(ctx context.Context) (*models.FirewallStatusResponse, error) {
	return executeWithFallback(c, ctx, 0, func(target *SlaveClient, reqCtx context.Context) (*models.FirewallStatusResponse, error) {
		return target.getFirewallStatus(reqCtx)
	})
}

func (c *SlaveClient) getFirewallStatus(ctx context.Context) (*models.FirewallStatusResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v1/firewall", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-API-Key", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errResp map[string]string
		_ = json.NewDecoder(resp.Body).Decode(&errResp)
		return nil, responseStatusError{resp.StatusCode, fmt.Sprintf("slave get firewall status failed with status %d: %s", resp.StatusCode, errResp["error"])}
	}

	var res models.FirewallStatusResponse
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	return &res, nil
}
