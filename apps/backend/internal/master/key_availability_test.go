package master_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/auth"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
)

func TestCreateKeyRejectsBlockedNode(t *testing.T) {
	server, _, store, cleanup := setupTestEnvironment(t)
	defer cleanup()
	ctx := context.Background()

	admin, err := store.GetUserByUsername(ctx, "Forve")
	if err != nil {
		t.Fatal(err)
	}
	token := mustAdminToken(t, admin)
	if err := store.SetNodeBlockedStatus(ctx, 1, true, "test block"); err != nil {
		t.Fatal(err)
	}

	rec := createKeyRequest(t, server, token, 1, "Blocked node", "awg")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("blocked node create = HTTP %d, want 503: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(strings.ToLower(rec.Body.String()), "недоступ") {
		t.Fatalf("expected a clear unavailable message, got %s", rec.Body.String())
	}
}

func TestCreateKeyRejectsUnreachableNode(t *testing.T) {
	server, _, store, cleanup := setupTestEnvironment(t)
	defer cleanup()
	ctx := context.Background()

	admin, err := store.GetUserByUsername(ctx, "Forve")
	if err != nil {
		t.Fatal(err)
	}
	token := mustAdminToken(t, admin)
	offline, err := store.CreateNode(ctx, "Offline node", "direct", "NLD", "", "http://127.0.0.1:1", "offline-key", false, false, false)
	if err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	rec := createKeyRequest(t, server, token, offline.ID, "Offline node", "awg")
	elapsed := time.Since(start)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unreachable node create = HTTP %d, want 503: %s", rec.Code, rec.Body.String())
	}
	if elapsed > 10*time.Second {
		t.Fatalf("preflight health check took %s; expected a fast failure", elapsed)
	}
}

func TestDeleteKeyKeepsRecordWhenRevokeFails(t *testing.T) {
	server, _, store, cleanup := setupTestEnvironment(t)
	defer cleanup()
	ctx := context.Background()

	admin, err := store.GetUserByUsername(ctx, "Forve")
	if err != nil {
		t.Fatal(err)
	}
	token := mustAdminToken(t, admin)
	offline, err := store.CreateNode(ctx, "Offline node", "direct", "NLD", "", "http://127.0.0.1:1", "offline-key", false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	key, err := store.CreateClientConfig(ctx, admin.ID, offline.ID, "u1_offline", "Offline", "pub", "10.0.0.2", "awg")
	if err != nil {
		t.Fatal(err)
	}

	rec := deleteKeyRequest(t, server, token, key.ID, false)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("delete on unreachable node = HTTP %d, want 502: %s", rec.Code, rec.Body.String())
	}
	if _, err := store.GetClientConfigByID(ctx, key.ID); err != nil {
		t.Fatalf("record must remain after a failed revoke: %v", err)
	}
}

func TestDeleteKeyForceRemovesRecordAndAudits(t *testing.T) {
	server, _, store, cleanup := setupTestEnvironment(t)
	defer cleanup()
	ctx := context.Background()

	admin, err := store.GetUserByUsername(ctx, "Forve")
	if err != nil {
		t.Fatal(err)
	}
	token := mustAdminToken(t, admin)
	offline, err := store.CreateNode(ctx, "Offline node", "direct", "NLD", "", "http://127.0.0.1:1", "offline-key", false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	key, err := store.CreateClientConfig(ctx, admin.ID, offline.ID, "u1_offline", "Offline", "pub", "10.0.0.2", "awg")
	if err != nil {
		t.Fatal(err)
	}

	rec := deleteKeyRequest(t, server, token, key.ID, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("force delete = HTTP %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if _, err := store.GetClientConfigByID(ctx, key.ID); err == nil {
		t.Fatal("force delete must remove the local record")
	}

	logs, _, err := store.ListAuditLogs(ctx, models.AuditLogFilter{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range logs {
		if entry.Action == "key_force_delete" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("force delete must be written to the audit log")
	}
}

func TestDeleteKeyTreatsSlave404AsSuccess(t *testing.T) {
	server, _, store, cleanup := setupTestEnvironment(t)
	defer cleanup()
	ctx := context.Background()

	admin, err := store.GetUserByUsername(ctx, "Forve")
	if err != nil {
		t.Fatal(err)
	}
	token := mustAdminToken(t, admin)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			http.NotFound(w, r)
			return
		}
		http.NotFound(w, r)
	}))
	defer fake.Close()
	node, err := store.CreateNode(ctx, "Fake node", "direct", "NLD", "", fake.URL, "fake-key", false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	key, err := store.CreateClientConfig(ctx, admin.ID, node.ID, "u1_missing", "Missing", "pub", "10.0.0.3", "awg")
	if err != nil {
		t.Fatal(err)
	}

	rec := deleteKeyRequest(t, server, token, key.ID, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete with slave 404 = HTTP %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if _, err := store.GetClientConfigByID(ctx, key.ID); err == nil {
		t.Fatal("idempotent 404 must remove the local record")
	}
}

func mustAdminToken(t *testing.T, user *models.User) string {
	t.Helper()
	jwt := auth.NewJWTManager("test-jwt-secret-xyz", time.Hour)
	token, err := jwt.GenerateToken(user)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func createKeyRequest(t *testing.T, server interface{ Handler() http.Handler }, token string, nodeID int64, name, protocol string) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(models.CreateKeyRequest{NodeID: nodeID, DeviceName: name, Protocol: protocol})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/keys", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, req)
	return rec
}

func deleteKeyRequest(t *testing.T, server interface{ Handler() http.Handler }, token string, keyID int64, force bool) *httptest.ResponseRecorder {
	t.Helper()
	path := fmt.Sprintf("/api/v1/keys/%d", keyID)
	if force {
		path += "?force=true"
	}
	req := httptest.NewRequest(http.MethodDelete, path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, req)
	return rec
}
