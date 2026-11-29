package masterclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMasterClientRegisterNode(t *testing.T) {
	var receivedPayload RegisterNodePayload

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.URL.Path == "/api/v1/admin/nodes" && r.Method == http.MethodPost {
			if r.Header.Get("Authorization") != "Bearer secret-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if err := json.NewDecoder(r.Body).Decode(&receivedPayload); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"id":     "node-123",
				"status": "active",
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	client := NewClient(server.URL, "secret-token")
	if err := client.CheckHealth(context.Background()); err != nil {
		t.Fatalf("health check failed: %v", err)
	}

	payload := RegisterNodePayload{
		Name:         "s1-frankfurt",
		Type:         "slave",
		CountryCode:  "DEU",
		PortProfile:  "stealth_quic",
		AWGPort:      51820,
		HysteriaPort: 443,
		HasHysteria:  true,
	}

	if err := client.RegisterNode(context.Background(), payload); err != nil {
		t.Fatalf("register node failed: %v", err)
	}

	if receivedPayload.Name != "s1-frankfurt" || !receivedPayload.HasHysteria {
		t.Fatalf("unexpected payload received by server: %+v", receivedPayload)
	}
}
