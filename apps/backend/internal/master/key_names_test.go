package master_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/auth"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/runner"
)

func TestCreateKeyNamesAreUniquePerUser(t *testing.T) {
	server, slave, store, cleanup := setupTestEnvironment(t)
	defer cleanup()
	ctx := context.Background()
	handler := server.Handler()

	admin, err := store.GetUserByUsername(ctx, "Forve")
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.CreateUser(ctx, "other-key-owner", "test-password")
	if err != nil {
		t.Fatal(err)
	}
	jwt := auth.NewJWTManager("test-jwt-secret-xyz", time.Hour)
	adminToken, err := jwt.GenerateToken(admin)
	if err != nil {
		t.Fatal(err)
	}
	otherToken, err := jwt.GenerateToken(other)
	if err != nil {
		t.Fatal(err)
	}
	secondNode, err := store.CreateNode(ctx, "Second node", "direct", "NLD", "", slave.URL, "slave-secret-123", false, false, true)
	if err != nil {
		t.Fatal(err)
	}

	create := func(token, name string, nodeID int64, protocol string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(models.CreateKeyRequest{NodeID: nodeID, DeviceName: name, Protocol: protocol})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/keys", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	checkCreated := func(rec *httptest.ResponseRecorder, displayName string) models.ClientConfig {
		t.Helper()
		var key models.ClientConfig
		if rec.Code != http.StatusCreated {
			t.Fatalf("create %q: HTTP %d: %s", displayName, rec.Code, rec.Body.String())
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &key); err != nil {
			t.Fatal(err)
		}
		if key.DeviceName != displayName || runner.ValidateClientName(key.ClientName) != nil {
			t.Fatalf("unexpected names: %q, %q", key.DeviceName, key.ClientName)
		}
		return key
	}

	longName := strings.Repeat("щ", 64)
	checkCreated(create(adminToken, longName, 1, "awg"), longName)
	if rec := create(adminToken, longName+"щ", 1, "awg"); rec.Code != http.StatusBadRequest {
		t.Fatalf("too long: HTTP %d", rec.Code)
	}
	checkCreated(create(adminToken, "Айфон", 1, "awg"), "Айфон")
	if rec := create(adminToken, "  АЙФОН ", secondNode.ID, "hysteria2"); rec.Code != http.StatusConflict {
		t.Fatalf("same owner on another node and protocol: HTTP %d", rec.Code)
	}
	first := checkCreated(create(adminToken, "Мой телефон", 1, "hysteria2"), "Мой телефон")
	second := checkCreated(create(adminToken, "Moy telefon", 1, "hysteria2"), "Moy telefon")
	if first.ClientName == second.ClientName {
		t.Fatal("two display names transliterated to the same Slave identifier")
	}
	if rec := create(otherToken, "Айфон", 1, "awg"); rec.Code != http.StatusForbidden {
		t.Fatalf("inactive owner: HTTP %d", rec.Code)
	}
	if err := store.SetUserActive(ctx, other.ID, true); err != nil {
		t.Fatal(err)
	}
	checkCreated(create(otherToken, "Айфон", 1, "awg"), "Айфон")

	responses := make(chan int, 2)
	for range 2 {
		go func() { responses <- create(adminToken, "Параллельный", 1, "awg").Code }()
	}
	a, b := <-responses, <-responses
	if !((a == http.StatusCreated && b == http.StatusConflict) || (a == http.StatusConflict && b == http.StatusCreated)) {
		t.Fatalf("concurrent creation: HTTP %d and %d", a, b)
	}

	// Existing duplicate rows keep the original peer identifiers and remain readable.
	for _, peer := range []string{"legacy_phone_one", "legacy_phone_two"} {
		if _, err := store.DB().Exec(`INSERT INTO client_configs (user_id, node_id, client_name, device_name) VALUES (?, 1, ?, 'Legacy phone')`, admin.ID, peer); err != nil {
			t.Fatal(err)
		}
	}
	if rec := create(adminToken, " legacy PHONE ", 1, "awg"); rec.Code != http.StatusConflict {
		t.Fatalf("legacy duplicate check: HTTP %d", rec.Code)
	}
	keys, err := store.ListClientConfigsByUser(ctx, admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	legacyCount := 0
	for _, key := range keys {
		if strings.HasPrefix(key.ClientName, "legacy_phone_") && key.DeviceName == "Legacy phone" {
			legacyCount++
		}
	}
	if legacyCount != 2 {
		t.Fatalf("legacy rows preserved: %d of 2", legacyCount)
	}
}
