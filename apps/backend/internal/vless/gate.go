package vless

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
)

// Backend is the client lifecycle contract used by the Slave API.
type Backend interface {
	Available(context.Context) bool
	List() ([]models.ClientListItem, error)
	Manage(context.Context, string, string) (*models.ClientResponse, error)
}

var errGateToken = errors.New("Gate token unavailable")

const defaultGateURL = "http://127.0.0.1:9081/v1"
const defaultGateTokenPath = "/etc/avari-server-gate/token"

var validName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
var validUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// NewBackend keeps any pre-existing dedicated configuration on the legacy
// backend. Gate currently cannot import existing UUIDs or Reality private keys.
func NewBackend(host, mode, gateURL, tokenPath, legacyPath string) (Backend, error) {
	if legacyPath == "" {
		legacyPath = Path
	}
	if mode == "" {
		mode = "auto"
	}
	_, err := os.Lstat(legacyPath)
	legacyExists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("cannot inspect legacy VLESS configuration")
	}
	switch mode {
	case "auto":
		if legacyExists {
			mode = "legacy"
		} else {
			mode = "gate"
		}
	case "gate":
		if legacyExists {
			return nil, errors.New("legacy VLESS configuration exists; safe migration to Gate is not supported")
		}
	case "legacy":
	default:
		return nil, errors.New("invalid VLESS backend")
	}
	if mode == "legacy" {
		s := New(host)
		s.File = legacyPath
		return s, nil
	}
	return newGateStore(host, gateURL, tokenPath)
}

type gateStore struct {
	host, base, tokenPath string
	client                *http.Client
}

type gateClient struct {
	Name        string  `json:"name"`
	UUID        string  `json:"uuid"`
	Port        int     `json:"port"`
	PublicKey   string  `json:"public_key"`
	ShortID     *string `json:"short_id"`
	SNI         string  `json:"sni"`
	Flow        *string `json:"flow"`
	Fingerprint string  `json:"fingerprint"`
}

func newGateStore(host, base, tokenPath string) (*gateStore, error) {
	if base == "" {
		base = defaultGateURL
	}
	if tokenPath == "" {
		tokenPath = defaultGateTokenPath
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.TrimRight(u.Path, "/") != "/v1" || net.ParseIP(u.Hostname()) == nil || !net.ParseIP(u.Hostname()).IsLoopback() || u.Port() == "" {
		return nil, errors.New("Gate API must use a literal loopback HTTP address and /v1")
	}
	return &gateStore{host: host, base: strings.TrimRight(base, "/"), tokenPath: tokenPath, client: &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (s *gateStore) request(ctx context.Context, method, path string, body any, out any) (int, error) {
	tokenBytes, err := os.ReadFile(s.tokenPath)
	if err != nil || strings.TrimSpace(string(tokenBytes)) == "" {
		return 0, errGateToken
	}
	var payload io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		payload = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.base+path, payload)
	if err != nil {
		return 0, errors.New("invalid Gate request")
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(tokenBytes)))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return 0, errors.New("Gate request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("Gate returned HTTP %d", resp.StatusCode)
	}
	if out != nil && json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out) != nil {
		return resp.StatusCode, errors.New("invalid Gate response")
	}
	return resp.StatusCode, nil
}

// Readiness preserves legacy and custom Backend implementations.
func Readiness(ctx context.Context, backend Backend) (bool, models.VlessReason) {
	if gate, ok := backend.(*gateStore); ok {
		reason := gate.unavailableReason(ctx)
		return reason == "", reason
	}
	if backend != nil && backend.Available(ctx) {
		return true, ""
	}
	return false, models.VlessConfig
}

func (s *gateStore) Available(ctx context.Context) bool {
	return s.unavailableReason(ctx) == ""
}

func (s *gateStore) unavailableReason(ctx context.Context) models.VlessReason {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var status struct {
		Installed  bool `json:"installed"`
		Active     bool `json:"systemd_active"`
		Configured bool `json:"configured"`
		Port       int  `json:"port"`
	}
	code, err := s.request(ctx, http.MethodGet, "/vless/status", nil, &status)
	if err != nil {
		return gateReadinessFailure(code, err)
	}
	if !status.Installed || !status.Active || !status.Configured || status.Port <= 0 || status.Port > 65535 {
		return models.VlessConfig
	}
	conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(status.Port)))
	if err != nil {
		return models.VlessListener
	}
	_ = conn.Close()
	var clients struct {
		Clients []string `json:"clients"`
	}
	code, err = s.request(ctx, http.MethodGet, "/vless/clients", nil, &clients)
	if err != nil {
		return gateReadinessFailure(code, err)
	}
	if clients.Clients == nil {
		return models.VlessGateCapabilities
	}
	return ""
}

func gateReadinessFailure(code int, err error) models.VlessReason {
	switch {
	case errors.Is(err, errGateToken), code == http.StatusUnauthorized, code == http.StatusForbidden:
		return models.VlessGateToken
	case code == http.StatusNotFound, code == http.StatusMethodNotAllowed, code == http.StatusOK:
		return models.VlessGateCapabilities
	default:
		return models.VlessGateUnavailable
	}
}

func (s *gateStore) List() ([]models.ClientListItem, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var body struct {
		Clients []string `json:"clients"`
	}
	if _, err := s.request(ctx, http.MethodGet, "/vless/clients", nil, &body); err != nil {
		return nil, err
	}
	if body.Clients == nil {
		return nil, errors.New("invalid Gate client list")
	}
	items := make([]models.ClientListItem, 0, len(body.Clients))
	for _, name := range body.Clients {
		if !validName.MatchString(name) || name == "." || name == ".." {
			return nil, errors.New("invalid Gate client name")
		}
		items = append(items, models.ClientListItem{Name: name, Status: "active"})
	}
	return items, nil
}

func (s *gateStore) Manage(ctx context.Context, method, name string) (*models.ClientResponse, error) {
	if !validName.MatchString(name) || name == "." || name == ".." {
		return nil, errors.New("invalid VLESS client name")
	}
	path := "/vless/clients/" + url.PathEscape(name)
	var payload any
	switch method {
	case http.MethodPost:
		path = "/vless/clients"
		payload = struct {
			Name string `json:"name"`
		}{name}
	case http.MethodGet, http.MethodDelete:
	default:
		return nil, errors.New("unsupported VLESS operation")
	}
	var p gateClient
	var out any = &p
	if method == http.MethodDelete {
		out = nil
	}
	code, err := s.request(ctx, method, path, payload, out)
	if code == http.StatusNotFound {
		if method == http.MethodDelete {
			return nil, nil
		}
		return nil, os.ErrNotExist
	}
	if err != nil {
		return nil, err
	}
	if method == http.MethodDelete {
		return nil, nil
	}
	pub, err := base64.RawURLEncoding.DecodeString(p.PublicKey)
	if p.Name != name || !validUUID.MatchString(p.UUID) || err != nil || len(pub) != 32 || p.Flow == nil || p.ShortID == nil {
		return nil, errors.New("invalid Gate VLESS profile")
	}
	return (Profile{Server: s.host, Port: p.Port, UUID: p.UUID, PublicKey: p.PublicKey, SNI: p.SNI, ShortID: *p.ShortID, Flow: *p.Flow, Fingerprint: p.Fingerprint}).response(name, false)
}
