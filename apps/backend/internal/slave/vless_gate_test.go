package slave_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/runner"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/slave"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/vless"
)

func TestSlaveVLESSLifecycleThroughGate(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	clients := map[string]string{}
	gate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer gate-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/v1/vless/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"installed": true, "configured": true, "systemd_active": true, "port": listener.Addr().(*net.TCPAddr).Port})
		case r.URL.Path == "/v1/vless/clients" && r.Method == http.MethodGet:
			names := []string{}
			for n := range clients {
				names = append(names, n)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"clients": names})
		case r.URL.Path == "/v1/vless/clients" && r.Method == http.MethodPost:
			var req struct {
				Name string `json:"name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			id := "00000000-0000-4000-8000-000000000001"
			if req.Name == "bob" {
				id = "00000000-0000-4000-8000-000000000002"
			}
			clients[req.Name] = id
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"name": req.Name, "uuid": id, "port": 443, "public_key": base64.RawURLEncoding.EncodeToString(make([]byte, 32)), "short_id": "ab", "sni": "example.test", "flow": "xtls-rprx-vision", "fingerprint": "chrome"})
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
			_ = json.NewEncoder(w).Encode(map[string]any{"name": name, "uuid": id, "port": 443, "public_key": base64.RawURLEncoding.EncodeToString(make([]byte, 32)), "short_id": "ab", "sni": "example.test", "flow": "xtls-rprx-vision", "fingerprint": "chrome"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer gate.Close()
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("gate-secret"), 0600); err != nil {
		t.Fatal(err)
	}
	backend, err := vless.NewBackend("vpn.example.test", "gate", gate.URL+"/v1", path, filepath.Join(t.TempDir(), "legacy"))
	if err != nil {
		t.Fatal(err)
	}
	srv := slave.NewServer(slave.Config{APIKey: "slave-secret", VlessBackend: backend}, runner.NewMockRunner(true))
	call := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("X-API-Key", "slave-secret")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}
	var health models.HealthResponse
	if rec := call(http.MethodGet, "/health", ""); rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &health) != nil || !health.VlessAvailable {
		t.Fatalf("health failed: %d", rec.Code)
	}
	var profiles []models.ClientResponse
	for _, name := range []string{"alice", "bob"} {
		rec := call(http.MethodPost, "/api/v1/clients", `{"name":"`+name+`","protocol":"vless"}`)
		var profile models.ClientResponse
		if rec.Code != http.StatusCreated || rec.Header().Get("X-Avari-Protocol") != "vless" || json.Unmarshal(rec.Body.Bytes(), &profile) != nil {
			t.Fatalf("create %s: %d", name, rec.Code)
		}
		profiles = append(profiles, profile)
	}
	if profiles[0].VPNURI == profiles[1].VPNURI {
		t.Fatal("UUIDs were reused")
	}
	if rec := call(http.MethodDelete, "/api/v1/clients/alice?protocol=vless", ""); rec.Code != http.StatusOK {
		t.Fatalf("revoke: %d", rec.Code)
	}
	rec := call(http.MethodGet, "/api/v1/clients/bob?protocol=vless", "")
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("000000000002")) {
		t.Fatal("second client was lost")
	}
}

func TestSlaveLegacyVlessFenceEndpointStopsMutations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.json")
	if err := os.WriteFile(path, []byte(`{"inbounds":[{"port":443,"protocol":"vless","settings":{"clients":[],"decryption":"none"},"streamSettings":{"network":"tcp","security":"reality","realitySettings":{"privateKey":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","serverNames":["example.test"],"shortIds":["ab"]}}}],"outbounds":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	legacy := vless.New("vpn.example.test")
	legacy.File = path
	srv := slave.NewServer(slave.Config{APIKey: "slave-secret", VlessBackend: legacy}, runner.NewMockRunner(true))
	call := func(method, url, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, url, strings.NewReader(body))
		req.Header.Set("X-API-Key", "slave-secret")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}
	rec := call(http.MethodPost, "/api/v1/vless/legacy/fence", "")
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"fenced":"true"`)) {
		t.Fatalf("fence endpoint failed: %d %s", rec.Code, rec.Body.String())
	}
	var fence struct {
		SHA256 string `json:"sha256"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &fence); err != nil {
		t.Fatal(err)
	}
	if rec := call(http.MethodPost, "/api/v1/clients", `{"name":"new","protocol":"vless"}`); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("legacy mutation passed fence: %d %s", rec.Code, rec.Body.String())
	}
	body, _ := json.Marshal(map[string]string{"sha256": fence.SHA256})
	if rec := call(http.MethodPost, "/api/v1/vless/legacy/fence/cancel", string(body)); rec.Code != http.StatusOK {
		t.Fatalf("fence cancellation failed: %d %s", rec.Code, rec.Body.String())
	}
}
