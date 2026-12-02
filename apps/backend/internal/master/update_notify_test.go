package master_test

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestUpdateNotificationRequiresNodeSecret(t *testing.T) {
	s, _, store, cleanup := setupTestEnvironment(t)
	defer cleanup()
	nodes, err := store.ListNodes(t.Context())
	if err != nil || len(nodes) == 0 {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"node_id":%d,"current_version":"v1.0.0","latest_version":"v1.1.0"}`, nodes[0].ID)
	for _, tc := range []struct {
		key  string
		want int
	}{{"", 401}, {"wrong", 401}, {nodes[0].APIKey, 503}} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/update/notify", bytes.NewBufferString(body))
		req.Header.Set("X-API-Key", tc.key)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("got %d want %d: %s", rec.Code, tc.want, rec.Body.String())
		}
	}
}
