package master_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/auth"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
)

func TestVlessKeyLifecycle(t *testing.T) {
	masterSrv, _, store, cleanup := setupTestEnvironment(t)
	defer cleanup()
	var supported, refuse atomic.Bool
	var clientName atomic.Value
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			json.NewEncoder(w).Encode(models.HealthResponse{VlessAvailable: supported.Load()})
			return
		}
		if !supported.Load() || r.Header.Get("X-API-Key") != "test-secret" {
			t.Error("unexpected credential operation")
			w.WriteHeader(403)
			return
		}
		if r.Method == "POST" {
			var req models.ClientCreateRequest
			json.NewDecoder(r.Body).Decode(&req)
			if req.Protocol != "vless" {
				t.Error("wrong protocol")
			}
			clientName.Store(req.Name)
		} else if r.URL.Query().Get("protocol") != "vless" || !strings.HasSuffix(r.URL.Path, "/"+clientName.Load().(string)) {
			t.Error("incorrect credential reference")
		}
		if r.Method == "DELETE" {
			if refuse.Load() {
				w.WriteHeader(503)
				return
			}
			w.Header().Set("X-Avari-Protocol", "vless")
			json.NewEncoder(w).Encode(models.GenericSuccessResponse{Success: true})
			return
		}
		json.NewEncoder(w).Encode(models.ClientResponse{Name: clientName.Load().(string), Protocol: "vless", VPNURI: "vless://test", Config: "{}"})
	}))
	defer fake.Close()
	node, err := store.CreateNode(context.Background(), "Direct", "direct", "DE", "", fake.URL, "test-secret", false, false, false, false, true)
	if err != nil {
		t.Fatal(err)
	}
	token := ""
	call := func(method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		masterSrv.Handler().ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: %d, want %d: %s", method, path, rec.Code, want, rec.Body.String())
		}
		return rec
	}
	login := call("POST", "/api/v1/auth/login", `{"username":"Forve","password":"AdminPass123!"}`, 200)
	var auth models.LoginResponse
	json.Unmarshal(login.Body.Bytes(), &auth)
	token = auth.Token
	body := fmt.Sprintf(`{"protocol":"vless","device_name":"laptop","node_id":%d}`, node.ID)
	call("POST", "/api/v1/keys", body, 503)
	supported.Store(true)
	rec := call("POST", "/api/v1/keys", body, 201)
	var key models.ClientConfig
	if err := json.Unmarshal(rec.Body.Bytes(), &key); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/v1/keys/%d", key.ID)
	call("GET", path, "", 200)
	call("DELETE", fmt.Sprintf("/api/v1/admin/nodes/%d", node.ID), "", 409)
	refuse.Store(true)
	call("DELETE", path, "", 502)
	call("GET", path, "", 200)
	refuse.Store(false)
	call("DELETE", path, "", 200)
	call("GET", path, "", 404)
}

func TestCreateVlessReportsSafeReadinessReasonBeforeMutation(t *testing.T) {
	server, _, store, cleanup := setupTestEnvironment(t)
	defer cleanup()
	admin, err := store.GetUserByUsername(t.Context(), "Forve")
	if err != nil {
		t.Fatal(err)
	}
	token, err := auth.NewJWTManager("test-jwt-secret-xyz", time.Hour).GenerateToken(admin)
	if err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		reason, want models.VlessReason
	}{
		{models.VlessGateCapabilities, models.VlessGateCapabilities},
		{models.VlessListener, models.VlessListener},
		{"unexpected-fixture-secret", models.VlessSlaveHealth},
		{"", models.VlessSlaveHealth},
	} {
		t.Run(string(tt.reason), func(t *testing.T) {
			peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/health" || r.Header.Get("X-API-Key") != "fixture-token" {
					t.Errorf("unexpected readiness request")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				_ = json.NewEncoder(w).Encode(models.HealthResponse{Status: "ok", VlessReason: tt.reason})
			}))
			defer peer.Close()
			node, err := store.CreateNode(t.Context(), "VLESS fixture "+string(tt.reason), "direct", "NLD", "", peer.URL, "fixture-token", false, false, false, false, true)
			if err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(models.CreateKeyRequest{NodeID: node.ID, DeviceName: "Device", Protocol: "vless"})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/keys", bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			server.Handler().ServeHTTP(rec, req)
			var response struct {
				Reason models.VlessReason `json:"reason"`
			}
			if rec.Code != http.StatusServiceUnavailable || json.Unmarshal(rec.Body.Bytes(), &response) != nil || response.Reason != tt.want {
				t.Fatalf("unexpected readiness response: %d %s", rec.Code, rec.Body.String())
			}
			req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/admin/nodes/%d/diagnose", node.ID), nil)
			rec = httptest.NewRecorder()
			server.Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("diagnostic access without authentication: %d", rec.Code)
			}
			req.Header.Set("Authorization", "Bearer "+token)
			rec = httptest.NewRecorder()
			server.Handler().ServeHTTP(rec, req)
			var diagnostic struct {
				Enabled        bool               `json:"vless_enabled"`
				Available      bool               `json:"vless_available"`
				Reason         models.VlessReason `json:"vless_reason"`
				Recommendation string             `json:"recommendation"`
			}
			if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &diagnostic) != nil ||
				!diagnostic.Enabled || diagnostic.Available || diagnostic.Reason != tt.want || diagnostic.Recommendation == "" {
				t.Fatalf("unexpected operator diagnostic: %d %s", rec.Code, rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), "fixture-") || strings.Contains(rec.Body.String(), peer.URL) {
				t.Fatal("operator diagnostic leaked upstream metadata")
			}
		})
	}
}
