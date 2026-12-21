package master_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
	"net/http/httptest"
	"testing"
)

func TestAdminActivityFiltersBeforePagination(t *testing.T) {
	server, _, store, cleanup := setupTestEnvironment(t)
	defer cleanup()
	ctx := context.Background()
	user, err := store.CreateUser(ctx, "activity_user", "hash123")
	if err != nil {
		t.Fatal(err)
	}
	nodes, err := store.ListNodes(ctx)
	if err != nil || len(nodes) == 0 {
		t.Fatal("missing node", err)
	}
	for i := 0; i < 12; i++ {
		if _, err := store.CreateClientConfig(ctx, user.ID, nodes[0].ID, fmt.Sprintf("activity_%d", i), fmt.Sprintf("activity device %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	handler := server.Handler()
	body, _ := json.Marshal(models.LoginRequest{Username: "Forve", Password: "AdminPass123!"})
	login := httptest.NewRecorder()
	handler.ServeHTTP(login, httptest.NewRequest("POST", "/api/v1/auth/login", bytes.NewReader(body)))
	var auth models.LoginResponse
	if err := json.NewDecoder(login.Body).Decode(&auth); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		query                string
		count, length, pages int
	}{
		{"activity=never&search=activity&page=2&limit=5", 12, 5, 3},
		{"activity=online&search=activity&page=1&limit=5", 0, 0, 1},
		{"activity=zombies&search=activity&page=3&limit=5", 12, 2, 3},
	} {
		req := httptest.NewRequest("GET", "/api/v1/admin/keys?"+tc.query, nil)
		req.Header.Set("Authorization", "Bearer "+auth.Token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		var result models.PaginatedKeysResponse
		if rec.Code != 200 {
			t.Fatalf("%s: status %d", tc.query, rec.Code)
		}
		if err := json.NewDecoder(rec.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		if result.TotalCount != tc.count || len(result.Keys) != tc.length || result.TotalPages != tc.pages {
			t.Errorf("%s: %+v", tc.query, result)
		}
	}
}
