package mieru

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
)

// MieruUser represents a managed user credentials and metadata.
type MieruUser struct {
	Name      string    `json:"name"`
	Password  string    `json:"password"`
	CreatedAt time.Time `json:"created_at"`
	Pending   bool      `json:"pending,omitempty"`
}

// Store manages local client profiles and integration with Avari Server Gate.
type Store struct {
	mu             sync.RWMutex
	filePath       string
	mitaConfigPath string
	adminURL       string
	adminTokenPath string
	server         string
	port           int
	transport      string
	managedStart   bool
	httpClient     *http.Client
	users          map[string]MieruUser
}

// Config parameters for creating a new Store.
type Config struct {
	FilePath       string
	MitaConfigPath string
	AdminURL       string
	AdminTokenPath string
	Server         string
	Port           int
	Transport      string
	ManagedStart   bool
}

// NewStore creates and initializes a new Mieru user store.
func NewStore(cfg Config) (*Store, error) {
	if cfg.Server == "" {
		return nil, fmt.Errorf("MIERU_SERVER or NODE_DOMAIN is required")
	}
	if cfg.Port <= 0 {
		cfg.Port = 28443
	}
	if cfg.Transport == "" {
		cfg.Transport = "TCP"
	}
	if cfg.AdminURL == "" {
		cfg.AdminURL = "http://127.0.0.1:9081/v1"
	}
	if cfg.AdminTokenPath == "" {
		cfg.AdminTokenPath = "/etc/avari-server-gate/token"
	}
	if cfg.MitaConfigPath == "" {
		cfg.MitaConfigPath = "/etc/mita/server_config.json"
	}

	st := &Store{
		filePath:       cfg.FilePath,
		mitaConfigPath: cfg.MitaConfigPath,
		adminURL:       strings.TrimRight(cfg.AdminURL, "/"),
		adminTokenPath: cfg.AdminTokenPath,
		server:         cfg.Server,
		port:           cfg.Port,
		transport:      strings.ToUpper(cfg.Transport),
		managedStart:   cfg.ManagedStart,
		httpClient:     &http.Client{Timeout: 3 * time.Second},
		users:          make(map[string]MieruUser),
	}
	st.httpClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	if cfg.ManagedStart {
		// A managed start waits for Mita readiness, so allow more than the
		// short health-probe budget while still bounding every request.
		st.httpClient.Transport = &http.Transport{}
		st.httpClient.Timeout = 12 * time.Second
	}

	if err := st.load(); err != nil {
		if os.IsNotExist(err) {
			_ = os.MkdirAll(filepath.Dir(cfg.FilePath), 0755)
		} else {
			return nil, err
		}
	}

	return st, nil
}

// Server returns the configured server domain or IP.
func (s *Store) Server() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.server
}

// Port returns the listening port.
func (s *Store) Port() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.port
}

func (s *Store) getAdminToken() string {
	if s.adminTokenPath == "" {
		return ""
	}
	data, err := os.ReadFile(s.adminTokenPath)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// CheckServiceRunning checks whether mita is currently forwarding proxy traffic.
func (s *Store) CheckServiceRunning() bool {
	// An authoritative admin response distinguishes a live proxy from an idle daemon.
	token := s.getAdminToken()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.adminURL+"/status", nil)
	if err == nil {
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := s.httpClient.Do(req)
		if err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var status struct {
					Mita struct {
						ProxyRunning bool `json:"proxy_running"`
					} `json:"mita"`
				}
				if json.NewDecoder(resp.Body).Decode(&status) == nil {
					return status.Mita.ProxyRunning
				}
			}
		}
	}
	return false
}

func (s *Store) load() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := os.ReadFile(s.filePath)
	if err != nil {
		return err
	}

	var list []MieruUser
	if err := json.Unmarshal(data, &list); err != nil {
		return err
	}

	s.users = make(map[string]MieruUser)
	for _, u := range list {
		s.users[u.Name] = u
	}
	return nil
}

func (s *Store) save() error {
	_ = os.MkdirAll(filepath.Dir(s.filePath), 0755)

	list := make([]MieruUser, 0, len(s.users))
	for _, u := range s.users {
		list = append(list, u)
	}

	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}

	file, err := os.CreateTemp(filepath.Dir(s.filePath), ".mieru-users-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), s.filePath)
}

// AddUser generates credentials for a user, registers them in Avari Server Gate,
// and returns models.ClientResponse.
func (s *Store) AddUser(ctx context.Context, name string) (*models.ClientResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	u, exists := s.users[name]
	if s.managedStart {
		if err := s.addManagedUser(ctx, name, u, exists); err != nil {
			return nil, err
		}
		return s.buildResponse(s.users[name]), nil
	}
	if !exists {
		// Generate 16 bytes secure random password
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		pwd := hex.EncodeToString(b)

		u = MieruUser{
			Name:      name,
			Password:  pwd,
			CreatedAt: time.Now().UTC(),
		}

		if err := s.syncAddUser(ctx, u.Name, u.Password); err != nil {
			return nil, fmt.Errorf("sync Mieru user to mita: %w", err)
		}

		s.users[name] = u
		if err := s.save(); err != nil {
			delete(s.users, name)
			return nil, fmt.Errorf("save Mieru user: %w", err)
		}
	}

	return s.buildResponse(u), nil
}

// syncAddUser calls Avari Server Gate POST /v1/users.
func (s *Store) syncAddUser(ctx context.Context, name, password string) error {
	token := s.getAdminToken()
	reqBody, _ := json.Marshal(map[string]string{
		"name":     name,
		"password": password,
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.adminURL+"/users", bytes.NewReader(reqBody))
	if err != nil {
		return fmt.Errorf("build avari-server-gate request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("avari-server-gate add-user request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("avari-server-gate add-user returned status %d", resp.StatusCode)
	}
	return nil
}

// GetUser retrieves an existing user and returns ClientResponse.
func (s *Store) GetUser(ctx context.Context, name string) (*models.ClientResponse, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	u, exists := s.users[name]
	if !exists || u.Pending {
		return nil, fmt.Errorf("mieru user %s not found", name)
	}

	return s.buildResponse(u), nil
}

// RemoveUser deletes a user from the store and mita daemon.
func (s *Store) RemoveUser(ctx context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	u, exists := s.users[name]
	if !exists {
		return nil
	}
	if s.managedStart || u.Pending {
		if err := s.prepareManagedRemoval(ctx, u); err != nil {
			return err
		}
	}
	return s.removeUser(ctx, name)
}

func (s *Store) removeUser(ctx context.Context, name string) error {
	// Keep local state until Avari Server Gate confirms deletion (404 means already absent).
	token := s.getAdminToken()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, s.adminURL+"/users/"+url.PathEscape(name), nil)
	if err != nil {
		return fmt.Errorf("build avari-server-gate delete request: %w", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("avari-server-gate delete request failed: %w", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("avari-server-gate delete returned status %d", resp.StatusCode)
	}
	old := s.users[name]
	delete(s.users, name)
	if err := s.save(); err != nil {
		s.users[name] = old
		return fmt.Errorf("save Mieru user removal: %w", err)
	}
	return nil
}

// ListUsers returns all registered Mieru users.
func (s *Store) ListUsers(ctx context.Context) ([]models.ClientListItem, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	res := make([]models.ClientListItem, 0, len(s.users))
	for _, u := range s.users {
		if u.Pending {
			continue
		}
		res = append(res, models.ClientListItem{
			Name:      u.Name,
			CreatedAt: u.CreatedAt,
			Status:    "active",
		})
	}
	return res, nil
}

func (s *Store) buildResponse(u MieruUser) *models.ClientResponse {
	// 1. AvariGate Client Profile JSON (configs/profile.schema.json standard)
	profile := map[string]any{
		"protocol_type": "mieru",
		"server":        s.server,
		"server_port":   s.port,
		"transport":     s.transport,
		"username":      u.Name,
		"password":      u.Password,
	}
	configJSON, _ := json.MarshalIndent(profile, "", "  ")

	// 2. Simple Sharing Link:
	// mierus://username:password@server:port?profile=username&port=port&protocol=TCP#username
	uri := fmt.Sprintf("mierus://%s:%s@%s:%d?profile=%s&port=%d&protocol=%s#%s",
		u.Name, u.Password, s.server, s.port, u.Name, s.port, s.transport, u.Name)

	return &models.ClientResponse{
		Name:      u.Name,
		Config:    string(configJSON),
		Protocol:  "mieru",
		VPNURI:    uri,
		CreatedAt: u.CreatedAt.Format(time.RFC3339),
	}
}
