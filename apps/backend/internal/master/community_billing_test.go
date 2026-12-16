package master_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
)

func TestCommunityBillingAPI(t *testing.T) {
	server, _, store, cleanup := setupTestEnvironment(t)
	defer cleanup()
	h := server.Handler()
	ctx := context.Background()
	u, err := store.CreateUser(ctx, "billing-api", "billingPassword123!")
	if err != nil {
		t.Fatal(err)
	}
	if err = store.SetUserActive(ctx, u.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err = store.DB().Exec(`INSERT INTO billing_paid_until(user_id,paid_until) VALUES(?,?)`, u.ID, time.Now().UTC().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	call := func(method, path, token string, body any) *httptest.ResponseRecorder {
		var b bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&b).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, path, &b)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		return res
	}
	login := func(username, password string) string {
		t.Helper()
		res := call("POST", "/api/v1/auth/login", "", models.LoginRequest{Username: username, Password: password})
		if res.Code != 200 {
			t.Fatalf("login: %s", res.Body)
		}
		var v models.LoginResponse
		if err := json.Unmarshal(res.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v.Token
	}
	user := login("billing-api", "billingPassword123!")
	admin := login("Forve", "AdminPass123!")
	for _, path := range []string{"/api/v1/admin/billing/payments", "/api/v1/admin/billing/payments/1/review", "/api/v1/admin/billing/nodes/1/cost"} {
		method := "POST"
		if path == "/api/v1/admin/billing/nodes/1/cost" {
			method = "PUT"
		}
		res := call(method, path, user, map[string]any{})
		if res.Code != http.StatusForbidden {
			t.Fatalf("%s: %d %s", path, res.Code, res.Body)
		}
	}
	res := call("PUT", "/api/v1/admin/billing/nodes/1/cost", admin, map[string]any{"monthly_cost": 1000})
	if res.Code != 200 {
		t.Fatalf("cost: %d %s", res.Code, res.Body)
	}
	for _, value := range []float64{0, -1, 1.001} {
		res = call("POST", "/api/v1/billing/pay", user, map[string]any{"amount": value})
		if res.Code != 400 {
			t.Fatalf("invalid amount %v: %d %s", value, res.Code, res.Body)
		}
	}
	res = call("POST", "/api/v1/billing/pay", user, map[string]any{"amount": 300, "note": "wire"})
	if res.Code != 200 {
		t.Fatalf("submit: %d %s", res.Code, res.Body)
	}
	var status models.BillingStatusResponse
	if err = json.Unmarshal(res.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.Status != "pending" || status.IsDue || len(status.History) != 1 || status.Collection.Collected != 0 || status.Collection.Target != 1500 {
		t.Fatalf("pending: %+v", status)
	}
	id := status.History[0].ID
	res = call("POST", fmt.Sprintf("/api/v1/admin/billing/payments/%d/review", id), admin, map[string]any{"action": "confirm"})
	if res.Code != 200 {
		t.Fatalf("confirm: %d %s", res.Code, res.Body)
	}
	res = call("POST", fmt.Sprintf("/api/v1/admin/billing/payments/%d/review", id), admin, map[string]any{"action": "confirm"})
	if res.Code != 409 {
		t.Fatalf("duplicate confirm: %d %s", res.Code, res.Body)
	}
	res = call("GET", "/api/v1/billing/status", user, nil)
	if err = json.Unmarshal(res.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.Status != "paid" || status.DaysRemaining < 44 || status.Collection.Collected <= 0 {
		t.Fatalf("confirmed: %+v", status)
	}
	res = call("POST", "/api/v1/admin/billing/payments", admin, map[string]any{"user_id": u.ID, "amount": 100, "note": "cash"})
	if res.Code != 201 {
		t.Fatalf("admin record: %d %s", res.Code, res.Body)
	}
	res = call("POST", "/api/v1/billing/pay", user, map[string]any{"amount": 50})
	if err = json.Unmarshal(res.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	id = status.History[0].ID
	res = call("POST", fmt.Sprintf("/api/v1/admin/billing/payments/%d/review", id), admin, map[string]any{"action": "reject"})
	if res.Code != 200 {
		t.Fatalf("reject: %d %s", res.Code, res.Body)
	}
	res = call("GET", "/api/v1/billing/status", user, nil)
	if err = json.Unmarshal(res.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.Status != "paid" || status.History[0].Status != "rejected" {
		t.Fatalf("rejected: %+v", status)
	}
}
