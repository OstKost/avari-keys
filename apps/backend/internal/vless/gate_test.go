package vless

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func stringPointer(s string) *string { return &s }
func testFlow(name string) *string {
	if name == "bob" {
		return stringPointer("")
	}
	return stringPointer("xtls-rprx-vision")
}
func testShortID(name string) *string {
	if name == "bob" {
		return stringPointer("")
	}
	return stringPointer("ab")
}

func TestGateClientLifecycle(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var mu sync.Mutex
	clients := map[string]string{}
	var count int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer test-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/v1/vless/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"installed": true, "systemd_active": true, "configured": true, "port": listener.Addr().(*net.TCPAddr).Port})
		case r.URL.Path == "/v1/vless/clients" && r.Method == http.MethodGet:
			names := []string{}
			for name := range clients {
				names = append(names, name)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"clients": names})
		case r.URL.Path == "/v1/vless/clients" && r.Method == http.MethodPost:
			var req struct {
				Name string `json:"name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			id, ok := clients[req.Name]
			if !ok {
				count++
				if count == 1 {
					id = "00000000-0000-4000-8000-000000000001"
				} else {
					id = "00000000-0000-4000-8000-000000000002"
				}
				clients[req.Name] = id
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(gateClient{Name: req.Name, UUID: id, Port: 443, PublicKey: base64.RawURLEncoding.EncodeToString(make([]byte, 32)), ShortID: testShortID(req.Name), SNI: "example.test", Flow: testFlow(req.Name), Fingerprint: "chrome"})
		case strings.HasPrefix(r.URL.Path, "/v1/vless/clients/"):
			name := strings.TrimPrefix(r.URL.Path, "/v1/vless/clients/")
			id, ok := clients[name]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if r.Method == http.MethodDelete {
				delete(clients, name)
				w.WriteHeader(http.StatusNoContent)
				return
			}
			_ = json.NewEncoder(w).Encode(gateClient{Name: name, UUID: id, Port: 443, PublicKey: base64.RawURLEncoding.EncodeToString(make([]byte, 32)), ShortID: testShortID(name), SNI: "example.test", Flow: testFlow(name), Fingerprint: "chrome"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("test-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := NewBackend("vpn.example.test", "gate", server.URL+"/v1", token, filepath.Join(t.TempDir(), "absent"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if !b.Available(ctx) {
		t.Fatal("active Gate was not available")
	}
	a, err := b.Manage(ctx, http.MethodPost, "alice")
	if err != nil {
		t.Fatal(err)
	}
	bob, err := b.Manage(ctx, http.MethodPost, "bob")
	if err != nil {
		t.Fatal(err)
	}
	if a.VPNURI == bob.VPNURI || !strings.Contains(a.VPNURI, "000000000001") || !strings.Contains(bob.VPNURI, "000000000002") {
		t.Fatal("client identities are not distinct")
	}
	if strings.Contains(bob.VPNURI, "flow=") || strings.Contains(bob.VPNURI, "sid=") || !strings.Contains(bob.Config, `"flow": ""`) || !strings.Contains(bob.Config, `"reality_short_id": ""`) {
		t.Fatal("empty Gate flow was changed")
	}
	again, err := b.Manage(ctx, http.MethodGet, "alice")
	if err != nil || again.VPNURI != a.VPNURI {
		t.Fatal("existing profile changed")
	}
	if _, err := b.Manage(ctx, http.MethodDelete, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Manage(ctx, http.MethodGet, "alice"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("revoked user must be missing")
	}
	if _, err := b.Manage(ctx, http.MethodDelete, "alice"); err != nil {
		t.Fatal("repeated revoke must be idempotent")
	}
	if still, err := b.Manage(ctx, http.MethodGet, "bob"); err != nil || still.VPNURI != bob.VPNURI {
		t.Fatal("other client was lost")
	}
	list, err := b.List()
	if err != nil || len(list) != 1 || list[0].Name != "bob" {
		t.Fatalf("unexpected client list: %+v %v", list, err)
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if b.Available(ctx) {
		t.Fatal("Gate availability must require a listening Xray port")
	}
}

func TestGateSelectionPreservesLegacyAndRejectsUnsafeEndpoints(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.json")
	if err := os.WriteFile(path, []byte(`{"existing":"preserve"}`), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := NewBackend("vpn.example.test", "auto", "", "", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := b.(*Store); !ok {
		t.Fatal("legacy configuration must stay under legacy ownership")
	}
	if _, err := NewBackend("vpn.example.test", "gate", "", "", path); err == nil {
		t.Fatal("unsafe migration must fail closed")
	}
	for _, raw := range []string{"http://example.test:9081/v1", "http://127.0.0.1:9081/v1?x=y", "http://user:pass@127.0.0.1:9081/v1", "http://localhost:9081/v1"} {
		if _, err := newGateStore("vpn.example.test", raw, ""); err == nil {
			t.Fatalf("accepted unsafe Gate URL %q", raw)
		}
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != `{"existing":"preserve"}` {
		t.Fatal("legacy config changed")
	}
	link := filepath.Join(t.TempDir(), "legacy-link")
	if err := os.Symlink(filepath.Join(t.TempDir(), "missing"), link); err != nil {
		t.Fatal(err)
	}
	if _, err := NewBackend("vpn.example.test", "gate", "", "", link); err == nil {
		t.Fatal("dangling legacy symlink must prevent Gate migration")
	}
}

func TestGateRejectsRedirectAndMissingToken(t *testing.T) {
	var redirected bool
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { redirected = true }))
	defer target.Close()
	gate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) }))
	defer gate.Close()
	path := filepath.Join(t.TempDir(), "token")
	s, err := newGateStore("vpn.example.test", gate.URL+"/v1", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Manage(context.Background(), http.MethodGet, "alice"); err == nil {
		t.Fatal("missing token accepted")
	}
	if err := os.WriteFile(path, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Manage(context.Background(), http.MethodGet, "alice"); err == nil || redirected {
		t.Fatal("Gate redirect followed")
	}
	for _, name := range []string{".", "..", "invalid/name"} {
		if _, err := s.Manage(context.Background(), http.MethodGet, name); err == nil {
			t.Fatalf("unsafe name %q accepted", name)
		}
	}
}
