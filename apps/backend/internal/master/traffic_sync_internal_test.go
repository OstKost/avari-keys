package master

import (
	"context"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/storage"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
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
func TestTrafficFanoutSkipsBlockedNode(t *testing.T) {
	var calls atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()
	store, err := storage.NewSQLiteStorage(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	node, err := store.CreateNode(context.Background(), "blocked node", "direct", "DE", "", target.URL, "secret", false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetNodeBlockedStatus(context.Background(), node.ID, true, "test block"); err != nil {
		t.Fatal(err)
	}
	s := &Server{storage: store}
	applied, failed, errs := s.fanoutTrafficPolicy(context.Background(), "soft")
	if calls.Load() != 0 {
		t.Fatalf("blocked node was called %d times", calls.Load())
	}
	if applied != 0 || failed != 1 || len(errs) != 1 || !strings.Contains(errs[0], "синхронизация отложена") {
		t.Fatalf("unexpected result: applied=%d failed=%d errs=%v", applied, failed, errs)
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
