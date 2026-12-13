package slave_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/runner"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/slave"
)

type managedGate struct {
	mu           sync.Mutex
	users        map[string]string
	running      bool
	starts       int
	stops        int
	deleteStatus int
}

func (g *managedGate) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"mita": map[string]any{"proxy_running": g.running},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/config":
			users := make([]map[string]string, 0, len(g.users))
			for name := range g.users {
				users = append(users, map[string]string{"name": name})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"users": users})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/users":
			var body struct {
				Name     string `json:"name"`
				Password string `json:"password"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			g.users[body.Name] = body.Password
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"success":true}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/v1/users/"):
			if g.deleteStatus != 0 && g.deleteStatus != http.StatusOK {
				w.WriteHeader(g.deleteStatus)
				_, _ = w.Write([]byte(`{"error":"injected"}`))
				return
			}
			delete(g.users, strings.TrimPrefix(r.URL.Path, "/v1/users/"))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"success":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/service":
			var body struct {
				Action string `json:"action"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Action == "start" {
				g.starts++
				g.running = len(g.users) > 0
			} else {
				g.stops++
				g.running = false
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"success":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/profiles/export":
			var body struct {
				Username string `json:"username"`
				Password string `json:"password"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			password, exists := g.users[body.Username]
			if !exists {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if password != body.Password {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"protocol":"mieru"}`))
		default:
			http.NotFound(w, r)
		}
	})
}

func newMieruSlave(t *testing.T, gate *managedGate, managedStart string) (*slave.Server, string) {
	t.Helper()
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "token")
	if err := os.WriteFile(tokenFile, []byte("gate-token"), 0600); err != nil {
		t.Fatal(err)
	}
	admin := httptest.NewServer(gate.handler())
	t.Cleanup(admin.Close)
	t.Setenv("MIERU_ENABLED", "1")
	t.Setenv("MIERU_SERVER", "s2.example.test")
	t.Setenv("MIERU_USERS_PATH", filepath.Join(dir, "mieru_users.json"))
	t.Setenv("MIERU_ADMIN_URL", admin.URL+"/v1")
	t.Setenv("MIERU_TOKEN_PATH", tokenFile)
	t.Setenv(slave.ManagedStartEnv, managedStart)
	const apiKey = "managed-slave-key"
	srv := slave.NewServer(slave.Config{APIKey: apiKey}, runner.NewMockRunner(true))
	return srv, apiKey
}

func callSlave(t *testing.T, srv *slave.Server, apiKey, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("X-API-Key", apiKey)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

func TestMieruManagedStartThroughSlaveAPI(t *testing.T) {
	gate := &managedGate{users: map[string]string{}}
	srv, apiKey := newMieruSlave(t, gate, "true")

	rec := callSlave(t, srv, apiKey, http.MethodPost, "/api/v1/clients", models.ClientCreateRequest{Name: "u1_first", Protocol: "mieru"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("first key must be created through the normal Slave API: %d %s", rec.Code, rec.Body.String())
	}
	gate.mu.Lock()
	if !gate.running || gate.starts != 1 || len(gate.users) != 1 {
		t.Fatalf("first key must start Mita: running=%t starts=%d users=%v", gate.running, gate.starts, gate.users)
	}
	gate.mu.Unlock()

	health := callSlave(t, srv, apiKey, http.MethodGet, "/health", nil)
	if !strings.Contains(health.Body.String(), `"mieru_available":true`) {
		t.Fatalf("Slave health must report the live proxy: %s", health.Body.String())
	}

	if rec := callSlave(t, srv, apiKey, http.MethodDelete, "/api/v1/clients/u1_first", nil); rec.Code != http.StatusOK {
		t.Fatalf("revoke: %d %s", rec.Code, rec.Body.String())
	}
	gate.mu.Lock()
	if gate.running || gate.stops != 1 || len(gate.users) != 0 {
		t.Fatalf("revoking the last key must stop Mita: running=%t stops=%d users=%v", gate.running, gate.stops, gate.users)
	}
	gate.mu.Unlock()

	rec = callSlave(t, srv, apiKey, http.MethodPost, "/api/v1/clients", models.ClientCreateRequest{Name: "u1_next", Protocol: "mieru"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("key after empty proxy: %d %s", rec.Code, rec.Body.String())
	}
	gate.mu.Lock()
	defer gate.mu.Unlock()
	if !gate.running || gate.starts != 2 {
		t.Fatalf("the next key must start Mita again: running=%t starts=%d", gate.running, gate.starts)
	}
}

func TestMieruManagedRevokeFailureSurfacesToMaster(t *testing.T) {
	gate := &managedGate{users: map[string]string{}}
	srv, apiKey := newMieruSlave(t, gate, "true")
	if rec := callSlave(t, srv, apiKey, http.MethodPost, "/api/v1/clients", models.ClientCreateRequest{Name: "u1_last", Protocol: "mieru"}); rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}

	gate.mu.Lock()
	gate.deleteStatus = http.StatusInternalServerError
	gate.mu.Unlock()
	rec := callSlave(t, srv, apiKey, http.MethodDelete, "/api/v1/clients/u1_last", nil)
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "Mieru revocation not confirmed") {
		t.Fatalf("unconfirmed revocation must fail the API call: %d %s", rec.Code, rec.Body.String())
	}
	if got := callSlave(t, srv, apiKey, http.MethodGet, "/api/v1/clients/u1_last?protocol=mieru", nil); got.Code != http.StatusOK {
		t.Fatalf("failed revocation must keep the profile for retry: %d %s", got.Code, got.Body.String())
	}

	gate.mu.Lock()
	gate.deleteStatus = http.StatusOK
	gate.mu.Unlock()
	if rec := callSlave(t, srv, apiKey, http.MethodDelete, "/api/v1/clients/u1_last", nil); rec.Code != http.StatusOK {
		t.Fatalf("retried revoke: %d %s", rec.Code, rec.Body.String())
	}
	gate.mu.Lock()
	defer gate.mu.Unlock()
	if len(gate.users) != 0 {
		t.Fatalf("retried revoke must remove the Gate credential: %v", gate.users)
	}
}

func TestMieruManagedStartRequiresExactTrue(t *testing.T) {
	for _, value := range []string{"", "1", "false", "yes"} {
		t.Run("value="+value, func(t *testing.T) {
			gate := &managedGate{users: map[string]string{}}
			srv, apiKey := newMieruSlave(t, gate, value)
			rec := callSlave(t, srv, apiKey, http.MethodPost, "/api/v1/clients", models.ClientCreateRequest{Name: "u1_legacy", Protocol: "mieru"})
			if rec.Code != http.StatusCreated {
				t.Fatalf("legacy key creation must keep working: %d %s", rec.Code, rec.Body.String())
			}
			gate.mu.Lock()
			defer gate.mu.Unlock()
			if gate.starts != 0 || gate.running || len(gate.users) != 1 {
				t.Fatalf("managed start must stay disabled for MIERU_MANAGED_START=%q: starts=%d running=%t users=%v", value, gate.starts, gate.running, gate.users)
			}
		})
	}
}
