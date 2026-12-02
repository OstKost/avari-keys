package slave_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/runner"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/slave"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/update"
)

func TestUpdateModeRequiresKeyAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	u, err := update.NewWorker(update.Config{StatePath: path, CurrentVersion: "v1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	s := slave.NewServer(slave.Config{APIKey: "secret", Updater: u}, runner.NewMockRunner(true))
	for _, tc := range []struct {
		key, body string
		want      int
	}{{"", `{"mode":"off"}`, 401}, {"secret", `{"mode":"bad"}`, 400}, {"secret", `{"mode":"notify"}`, 500}, {"secret", `{"mode":"off"}`, 200}} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/update/mode", bytes.NewBufferString(tc.body))
		req.Header.Set("X-API-Key", tc.key)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("body %s: got %d want %d", tc.body, rec.Code, tc.want)
		}
	}
	loaded, err := update.NewWorker(update.Config{StatePath: path, CurrentVersion: "v1.0.0"})
	if err != nil || loaded.Mode() != "off" {
		t.Fatalf("mode did not persist: %v", err)
	}
	get := httptest.NewRequest(http.MethodGet, "/api/v1/update/mode", nil)
	get.Header.Set("X-API-Key", "secret")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, get)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"mode":"off"`)) {
		t.Fatalf("GET mode: %d %s", rec.Code, rec.Body.String())
	}
}

func TestUpdateModeExposesPersistedConfirmation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	if err := os.WriteFile(path+".status", []byte(`{"state":"confirmed","previous_version":"v1.0.0","target_version":"v1.1.0"}`), 0600); err != nil {
		t.Fatal(err)
	}
	u, err := update.NewWorker(update.Config{StatePath: path, CurrentVersion: "v1.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	s := slave.NewServer(slave.Config{APIKey: "secret", Updater: u}, runner.NewMockRunner(true))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/update/mode", nil)
	req.Header.Set("X-API-Key", "secret")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"state":"confirmed"`)) {
		t.Fatalf("missing confirmation: %d %s", rec.Code, rec.Body.String())
	}
}
