package master

import (
	"context"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/storage"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestTrafficSyncRepeatsAndStops(t *testing.T) {
	var calls atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "secret" {
			t.Error("missing key")
		}
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()
	store, err := storage.NewSQLiteStorage(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err = store.CreateNode(context.Background(), "node", "direct", "DE", "", target.URL, "secret", false, false, false); err != nil {
		t.Fatal(err)
	}
	s := &Server{storage: store}
	s.startTrafficSyncInterval(context.Background(), 10*time.Millisecond)
	deadline := time.After(2 * time.Second)
	for calls.Load() < 4 {
		select {
		case <-deadline:
			t.Fatal("periodic sync did not run")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	s.trafficCancel()
	<-s.trafficDone
	count := calls.Load()
	time.Sleep(30 * time.Millisecond)
	if calls.Load() != count {
		t.Fatal("sync continued after cancellation")
	}
}
func TestBlocklistReadErrorStopsFanout(t *testing.T) {
	store, err := storage.NewSQLiteStorage(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	store.Close()
	s := &Server{storage: store}
	_, failed, errs := s.fanoutTrafficPolicy(context.Background(), "soft")
	if failed == 0 || len(errs) == 0 {
		t.Fatal("storage failure was hidden")
	}
}
