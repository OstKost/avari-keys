package monitor

import (
	"context"
	"testing"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
)

func TestAPIStatusIndependentAndStale(t *testing.T) {
	h := NewHealthChecker(Config{Interval: time.Minute})
	n := models.Node{ID: 1}
	if got := h.apiStatus(n); got.State != "unknown" {
		t.Fatalf("initial: %+v", got)
	}
	h.publishHealth(n, true, 1, &models.HealthResponse{Status: "ok", ViaBackup: true}, nil, false)
	if got := h.apiStatus(n); got.State != "backup" {
		t.Fatalf("backup: %+v", got)
	}
	h.publishHealth(n, false, 0, nil, context.DeadlineExceeded, false)
	if got := h.apiStatus(n); got.State != "unavailable" || got.Category != "timeout" {
		t.Fatalf("timeout: %+v", got)
	}
	h.mu.Lock()
	status := h.apiStatuses[n.ID]
	status.CheckedAt = time.Now().Add(-4 * time.Minute)
	h.apiStatuses[n.ID] = status
	h.mu.Unlock()
	if got := h.apiStatus(n); got.State != "unknown" {
		t.Fatalf("stale: %+v", got)
	}
	n.IsBlocked = true
	if got := h.apiStatus(n); got.State != "blocked" {
		t.Fatalf("blocked: %+v", got)
	}
}

func TestAlertQueueDoesNotBlockAndCoalesces(t *testing.T) {
	h := NewHealthChecker(Config{})
	started, release, sent := make(chan struct{}), make(chan struct{}), make(chan int, 2)
	h.enqueueAlert("busy", func() { close(started); <-release })
	<-started
	h.enqueueAlert("node:1", func() { sent <- 1 })
	h.enqueueAlert("node:1", func() { sent <- 2 })
	close(release)
	select {
	case got := <-sent:
		if got != 2 {
			t.Fatalf("got old notification %d", got)
		}
	case <-time.After(time.Second):
		t.Fatal("queued notification did not run")
	}
}
