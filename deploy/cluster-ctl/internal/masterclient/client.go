package masterclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// RegisterNodePayload matches the Master Backend node creation contract
type RegisterNodePayload struct {
	Name              string `json:"name"`
	Type              string `json:"type"` // "cascade" | "direct"
	CountryCode       string `json:"country_code"`
	ProviderURL       string `json:"provider_url"`
	APIURL            string `json:"api_url"`
	APIKey            string `json:"api_key"`
	IsMobileOptimized bool   `json:"is_mobile_optimized"`
	IsBackup          bool   `json:"is_backup"`
	PortProfile       string `json:"port_profile"`
	AWGPort           int    `json:"awg_port"`
	HysteriaPort      int    `json:"hysteria_port"`
	HasHysteria       bool   `json:"has_hysteria"`
	HasMieru          bool   `json:"has_mieru"`
	HasVLESS          bool   `json:"has_vless"`
}

// Client interacts with the Avari Master Control Plane REST API
type Client struct {
	BaseURL    string
	AuthToken  string
	HTTPClient *http.Client
}

// NewClient creates a new Master API client
func NewClient(baseURL, authToken string) *Client {
	return &Client{
		BaseURL:   strings.TrimRight(baseURL, "/"),
		AuthToken: authToken,
		HTTPClient: &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// CheckHealth verifies connection to Master API
func (c *Client) CheckHealth(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, "GET", c.BaseURL+"/health", nil)
	if err != nil {
		return err
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("master api unreachable at %s: %w", c.BaseURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("master health returned status %d", resp.StatusCode)
	}
	return nil
}

// Login authenticates with Master API and stores the JWT token
func (c *Client) Login(ctx context.Context, username, password string) error {
	loginPayload := map[string]string{
		"username": username,
		"password": password,
	}
	body, err := json.Marshal(loginPayload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", c.BaseURL+"/api/v1/auth/login", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("login request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("login failed with status %d", resp.StatusCode)
	}

	var res struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return err
	}
	c.AuthToken = res.Token
	return nil
}

// ListNodes queries registered nodes from Master
func (c *Client) ListNodes(ctx context.Context) ([]map[string]interface{}, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", c.BaseURL+"/api/v1/admin/nodes", nil)
	if err != nil {
		return nil, err
	}
	if c.AuthToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.AuthToken)
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("list nodes returned %d", resp.StatusCode)
	}

	var nodes []map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&nodes); err != nil {
		return nil, err
	}
	return nodes, nil
}

// RegisterNode uses the atomic Master bootstrap endpoint and never falls back to unsafe POST.
func (c *Client) RegisterNode(ctx context.Context, payload RegisterNodePayload) (int64, error) {
	if strings.TrimSpace(payload.Name) == "" || strings.TrimSpace(payload.APIURL) == "" {
		return 0, fmt.Errorf("node name and API URL are required")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}

	url := c.BaseURL + "/api/v1/admin/nodes/bootstrap"
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}

	req.Header.Set("Content-Type", "application/json")
	if c.AuthToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.AuthToken)
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("failed to register node with master: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return 0, fmt.Errorf("master returned error %d", resp.StatusCode)
	}

	var result struct {
		ID int64 `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil || result.ID <= 0 {
		return 0, fmt.Errorf("master returned invalid node ID")
	}
	return result.ID, nil
}
