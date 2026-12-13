package mieru

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type fakeMita struct {
	mu           sync.Mutex
	users        map[string]string
	proxyRunning bool
	stops        int
	events       []string
	addStatus    int
	addApplies   bool
	addPassword  string
	exportStatus int
	stopStatus   int
	startStatus  int
}

func newFakeMita() *fakeMita {
	return &fakeMita{
		users:       map[string]string{},
		addStatus:   http.StatusCreated,
		stopStatus:  http.StatusOK,
		startStatus: http.StatusOK,
	}
}

func (f *fakeMita) record(event string) {
	f.events = append(f.events, event)
}

func (f *fakeMita) startCount() int {
	count := 0
	for _, event := range f.events {
		if event == "POST /service start" {
			count++
		}
	}
	return count
}

func (f *fakeMita) handler(t *testing.T) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/status":
			f.record("GET /status")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"mita": map[string]any{"proxy_running": f.proxyRunning},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/config":
			f.record("GET /config")
			type user struct {
				Name string `json:"name"`
			}
			users := make([]user, 0, len(f.users))
			for name := range f.users {
				users = append(users, user{Name: name})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"users": users})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/users":
			var body struct {
				Name     string `json:"name"`
				Password string `json:"password"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.record("POST /users " + body.Name)
			if f.addStatus != http.StatusCreated && !f.addApplies {
				w.WriteHeader(f.addStatus)
				_, _ = w.Write([]byte(`{"error":"injected"}`))
				return
			}
			password := body.Password
			if f.addPassword != "" {
				password = f.addPassword
			}
			f.users[body.Name] = password
			if f.addStatus != http.StatusCreated {
				// Simulate a mutation whose response was lost.
				w.WriteHeader(f.addStatus)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"success":true}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/v1/users/"):
			name := strings.TrimPrefix(r.URL.Path, "/v1/users/")
			f.record("DELETE /users " + name)
			delete(f.users, name)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"success":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/service":
			var body struct {
				Action string `json:"action"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.record("POST /service " + body.Action)
			if body.Action == "stop" {
				f.stops++
			}
			if body.Action == "stop" && f.stopStatus != http.StatusOK {
				w.WriteHeader(f.stopStatus)
				return
			}
			if body.Action == "start" && f.startStatus != http.StatusOK {
				w.WriteHeader(f.startStatus)
				return
			}
			// Mita cannot forward traffic with an empty user list.
			f.proxyRunning = body.Action == "start" && len(f.users) > 0
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"success":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/profiles/export":
			var body struct {
				Username string `json:"username"`
				Password string `json:"password"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.record("POST /profiles/export " + body.Username)
			if f.exportStatus != 0 {
				w.WriteHeader(f.exportStatus)
				return
			}
			password, exists := f.users[body.Username]
			switch {
			case !exists:
				w.WriteHeader(http.StatusNotFound)
			case password != body.Password:
				w.WriteHeader(http.StatusUnauthorized)
			default:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"protocol":"mieru"}`))
			}
		default:
			http.NotFound(w, r)
		}
	})
}

func newManagedStore(t *testing.T, gate *fakeMita) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "token")
	if err := os.WriteFile(tokenFile, []byte("test-token"), 0600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(gate.handler(t))
	t.Cleanup(server.Close)
	usersFile := filepath.Join(dir, "mieru_users.json")
	st, err := NewStore(Config{
		FilePath:       usersFile,
		AdminURL:       server.URL + "/v1",
		AdminTokenPath: tokenFile,
		Server:         "s2.example.net",
		Port:           28443,
		ManagedStart:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return st, usersFile
}

func TestManagedFirstUserStartsMitaAndIsVisible(t *testing.T) {
	gate := newFakeMita()
	st, _ := newManagedStore(t, gate)
	ctx := context.Background()

	resp, err := st.AddUser(ctx, "u1_first")
	if err != nil {
		t.Fatalf("first managed user: %v", err)
	}
	if !gate.proxyRunning || gate.startCount() != 1 {
		t.Fatalf("first user must start Mita exactly once: running=%t starts=%d", gate.proxyRunning, gate.startCount())
	}
	if password, ok := gate.users["u1_first"]; !ok || password == "" || !strings.Contains(resp.VPNURI, ":"+password+"@") {
		t.Fatalf("Gate credential and returned profile differ: users=%v uri=%q", gate.users, resp.VPNURI)
	}
	if got, err := st.GetUser(ctx, "u1_first"); err != nil || got.VPNURI != resp.VPNURI {
		t.Fatalf("activated profile must be readable: %v", err)
	}
	list, err := st.ListUsers(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "u1_first" {
		t.Fatalf("activated profile must be listed: %v %+v", err, list)
	}
}

func TestManagedRevokeLastStopsMitaAndNextKeyStartsItAgain(t *testing.T) {
	gate := newFakeMita()
	st, _ := newManagedStore(t, gate)
	ctx := context.Background()

	for _, name := range []string{"u1_first", "u1_second"} {
		if _, err := st.AddUser(ctx, name); err != nil {
			t.Fatalf("add %s: %v", name, err)
		}
	}
	if gate.startCount() != 1 {
		t.Fatalf("adding a user to a running Mita must not restart it: starts=%d", gate.startCount())
	}
	if err := st.RemoveUser(ctx, "u1_first"); err != nil {
		t.Fatalf("revoke first of two: %v", err)
	}
	if !gate.proxyRunning || len(gate.users) != 1 {
		t.Fatalf("revoking one of two users must leave Mita running: running=%t users=%v", gate.proxyRunning, gate.users)
	}
	if err := st.RemoveUser(ctx, "u1_second"); err != nil {
		t.Fatalf("revoke last: %v", err)
	}
	if gate.proxyRunning || len(gate.users) != 0 {
		t.Fatalf("revoking the last user must stop an empty Mita: running=%t users=%v", gate.proxyRunning, gate.users)
	}
	if _, err := st.GetUser(ctx, "u1_second"); err == nil {
		t.Fatal("revoked profile must not be readable")
	}
	if _, err := st.AddUser(ctx, "u1_third"); err != nil {
		t.Fatalf("key after empty proxy: %v", err)
	}
	if !gate.proxyRunning || gate.startCount() != 2 {
		t.Fatalf("the next key must start Mita again: running=%t starts=%d", gate.proxyRunning, gate.startCount())
	}
}

func TestManagedColdStartRefusesExistingGateUsers(t *testing.T) {
	gate := newFakeMita()
	gate.users["someone_else"] = "other-password"
	st, _ := newManagedStore(t, gate)
	_, err := st.AddUser(context.Background(), "u1_first")
	if err == nil || !strings.Contains(err.Error(), "stopped with existing") {
		t.Fatalf("stopped Mita with existing users must fail closed: %v", err)
	}
	if len(gate.users) != 1 || gate.proxyRunning {
		t.Fatalf("refused cold start must not mutate Gate: users=%v running=%t", gate.users, gate.proxyRunning)
	}
	if list, _ := st.ListUsers(context.Background()); len(list) != 0 {
		t.Fatalf("refused cold start must not leave a local profile: %+v", list)
	}
}

func TestManagedLostAddResponseAdoptsExactCredential(t *testing.T) {
	gate := newFakeMita()
	gate.addStatus = http.StatusInternalServerError
	gate.addApplies = true
	st, _ := newManagedStore(t, gate)
	ctx := context.Background()
	resp, err := st.AddUser(ctx, "u1_lost")
	if err != nil {
		t.Fatalf("a stored credential with a lost response must be adopted: %v", err)
	}
	if len(gate.users) != 1 || !strings.Contains(resp.VPNURI, ":"+gate.users["u1_lost"]+"@") {
		t.Fatalf("adopted credential does not match Gate: users=%v uri=%q", gate.users, resp.VPNURI)
	}
	if !gate.proxyRunning {
		t.Fatal("adopted credential must start Mita before returning the key")
	}
}

func TestManagedLostAddResponseRejectsDifferentCredential(t *testing.T) {
	gate := newFakeMita()
	gate.addStatus = http.StatusInternalServerError
	gate.addApplies = true
	gate.addPassword = "different-password"
	st, _ := newManagedStore(t, gate)
	if _, err := st.AddUser(context.Background(), "u1_lost"); err == nil {
		t.Fatal("a mismatched Gate credential must never be adopted")
	}
	if gate.users["u1_lost"] != "different-password" {
		t.Fatal("a mismatched Gate credential must never be deleted")
	}
	if _, err := st.GetUser(context.Background(), "u1_lost"); err == nil {
		t.Fatal("an unconfirmed profile must not be readable")
	}
	if list, _ := st.ListUsers(context.Background()); len(list) != 0 {
		t.Fatalf("an unconfirmed profile must not be listed: %+v", list)
	}
}

func TestManagedPendingAbsentUserDoesNotBlockNextKey(t *testing.T) {
	gate := newFakeMita()
	gate.addStatus = http.StatusInternalServerError
	gate.exportStatus = http.StatusNotFound
	st, usersFile := newManagedStore(t, gate)
	if _, err := st.AddUser(context.Background(), "u1_failed"); err == nil {
		t.Fatal("an unconfirmed add must fail")
	}
	if list, _ := st.ListUsers(context.Background()); len(list) != 0 {
		t.Fatalf("failed add must clean its pending profile: %+v", list)
	}
	data, err := os.ReadFile(usersFile)
	if err != nil || len(data) != 0 && string(data) != "[]" {
		t.Fatalf("failed add must persist no pending profile: %q %v", data, err)
	}

	gate.addStatus = http.StatusCreated
	gate.exportStatus = 0
	if _, err := st.AddUser(context.Background(), "u1_next"); err != nil {
		t.Fatalf("the next key must not be blocked by a failed add: %v", err)
	}
	if !gate.proxyRunning || len(gate.users) != 1 {
		t.Fatalf("the next key must start Mita: users=%v running=%t", gate.users, gate.proxyRunning)
	}
}

func TestManagedRevokeReportsUnconfirmedStop(t *testing.T) {
	gate := newFakeMita()
	st, _ := newManagedStore(t, gate)
	ctx := context.Background()
	if _, err := st.AddUser(ctx, "u1_last"); err != nil {
		t.Fatal(err)
	}
	gate.stopStatus = http.StatusInternalServerError
	if err := st.RemoveUser(ctx, "u1_last"); err == nil {
		t.Fatal("unconfirmed Mita stop must fail the revocation")
	}
	if len(gate.users) != 1 || !gate.proxyRunning {
		t.Fatalf("failed revocation must keep Gate credential and proxy state: users=%v running=%t", gate.users, gate.proxyRunning)
	}
	if _, err := st.GetUser(ctx, "u1_last"); err != nil {
		t.Fatal("failed revocation must keep the local profile for retry")
	}

	gate.stopStatus = http.StatusOK
	if err := st.RemoveUser(ctx, "u1_last"); err != nil {
		t.Fatalf("retry after confirmed stop: %v", err)
	}
	if len(gate.users) != 0 || gate.proxyRunning {
		t.Fatalf("retried revocation must empty Gate and stop Mita: users=%v running=%t", gate.users, gate.proxyRunning)
	}
}

func TestManagedStateSurvivesReload(t *testing.T) {
	gate := newFakeMita()
	st, usersFile := newManagedStore(t, gate)
	if _, err := st.AddUser(context.Background(), "u1_persist"); err != nil {
		t.Fatal(err)
	}
	reloaded, err := NewStore(Config{
		FilePath:       usersFile,
		AdminURL:       st.adminURL,
		AdminTokenPath: st.adminTokenPath,
		Server:         "s2.example.net",
		Port:           28443,
		ManagedStart:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := reloaded.GetUser(context.Background(), "u1_persist"); err != nil || !strings.Contains(got.VPNURI, gate.users["u1_persist"]) {
		t.Fatalf("reloaded store lost the activated profile: %v %+v", err, got)
	}
	if mode := fileMode(t, usersFile); mode != 0600 {
		t.Fatalf("user store mode = %o, want 600", mode)
	}
}

func fileMode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func TestManagedRevokeStopsWhenGateReportsEmptyUsers(t *testing.T) {
	gate := newFakeMita()
	st, _ := newManagedStore(t, gate)
	ctx := context.Background()
	if _, err := st.AddUser(ctx, "u1_only"); err != nil {
		t.Fatal(err)
	}
	// An authoritative empty Gate list still means the proxy must not keep
	// forwarding a credential whose metadata is being removed.
	gate.mu.Lock()
	gate.users = map[string]string{}
	gate.mu.Unlock()
	if err := st.RemoveUser(ctx, "u1_only"); err != nil {
		t.Fatalf("revoke with empty Gate list: %v", err)
	}
	gate.mu.Lock()
	defer gate.mu.Unlock()
	if gate.stops != 1 || gate.proxyRunning {
		t.Fatalf("empty Gate list must stop Mita before removal: stops=%d running=%t", gate.stops, gate.proxyRunning)
	}
}
