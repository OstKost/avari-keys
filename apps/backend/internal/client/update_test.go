package client

import (
	"context"
	"encoding/json"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSetUpdateModeContract(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/v1/update/mode" || r.Header.Get("X-API-Key") != "secret" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		var req models.UpdateModeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Mode != models.UpdateNotify {
			t.Errorf("request: %+v %v", req, err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	if err := NewSlaveClient(server.URL, "secret").SetUpdateMode(context.Background(), models.UpdateNotify); err != nil {
		t.Fatal(err)
	}
}
