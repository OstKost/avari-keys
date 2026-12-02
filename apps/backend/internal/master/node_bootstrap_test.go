package master_test

import (
	"bytes"
	"encoding/json"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestBootstrapNodeAPIConcurrent(t *testing.T) {
	server, _, _, cleanup := setupTestEnvironment(t)
	defer cleanup()
	handler := server.Handler()
	body, _ := json.Marshal(models.LoginRequest{Username: "Forve", Password: "AdminPass123!"})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/auth/login", bytes.NewReader(body)))
	var login models.LoginResponse
	_ = json.NewDecoder(rec.Body).Decode(&login)
	if login.Token == "" {
		t.Fatal("login failed")
	}
	payload := models.AddNodeRequest{Name: "bootstrap-node", Type: "direct", APIURL: "https://bootstrap.example.test", APIKey: "secret"}
	data, _ := json.Marshal(payload)
	var wg sync.WaitGroup
	ids := make(chan int64, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest("PUT", "/api/v1/admin/nodes/bootstrap", bytes.NewReader(data))
			req.Header.Set("Authorization", "Bearer "+login.Token)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != 200 {
				t.Errorf("bootstrap status %d: %s", rec.Code, rec.Body.String())
				return
			}
			var node models.Node
			_ = json.NewDecoder(rec.Body).Decode(&node)
			ids <- node.ID
		}()
	}
	wg.Wait()
	close(ids)
	var id int64
	for got := range ids {
		if id == 0 {
			id = got
		}
		if id != got {
			t.Fatal("duplicate node")
		}
	}
	payload.APIKey = "other"
	data, _ = json.Marshal(payload)
	req := httptest.NewRequest("PUT", "/api/v1/admin/nodes/bootstrap", bytes.NewReader(data))
	req.Header.Set("Authorization", "Bearer "+login.Token)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != 409 {
		t.Fatalf("expected conflict, got %d", rec.Code)
	}
}
