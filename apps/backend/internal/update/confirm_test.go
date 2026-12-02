package update

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
)

func TestConfirmStartupRequiresTargetVersionAndHealthyListener(t *testing.T) {
	cfg := Config{StatePath: filepath.Join(t.TempDir(), "state"), CurrentVersion: "v1.1.0"}
	w, err := NewWorker(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w.mu.Lock()
	err = w.saveStatusLocked(models.UpdateInstallStatus{State: "pending", PreviousVersion: "v1.0.0", TargetVersion: "v1.1.0"})
	w.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	var serverVersion = "v1.0.0"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok","service":"avari-slave","version":"` + serverVersion + `"}`))
	}))
	defer srv.Close()
	addr := srv.Listener.Addr().(*net.TCPAddr)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := w.ConfirmStartup(ctx, addr); err == nil {
		t.Fatal("incorrect health version was confirmed")
	}
	if got := w.Status(); got.State != "pending" {
		t.Fatalf("unexpected status: %+v", got)
	}
	serverVersion = "v1.1.0"
	if err := w.ConfirmStartup(context.Background(), addr); err != nil {
		t.Fatal(err)
	}
	if got := w.Status(); got.State != "confirmed" || got.TargetVersion != "v1.1.0" {
		t.Fatalf("unexpected status: %+v", got)
	}
	reloaded, err := NewWorker(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Status(); got == nil || got.State != "confirmed" {
		t.Fatalf("confirmation not persisted: %+v", got)
	}
}

func TestConfirmStartupRejectsOldProcess(t *testing.T) {
	w, err := NewWorker(Config{StatePath: filepath.Join(t.TempDir(), "state"), CurrentVersion: "v1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	w.mu.Lock()
	err = w.saveStatusLocked(models.UpdateInstallStatus{State: "pending", TargetVersion: "v1.1.0"})
	w.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	err = w.ConfirmStartup(ctx, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1})
	if err == nil || w.Status().State != "pending" {
		t.Fatal("old process confirmed update")
	}
}

func TestConfirmStartupKeepsPendingWhenListenerUnavailable(t *testing.T) {
	w, err := NewWorker(Config{StatePath: filepath.Join(t.TempDir(), "state"), CurrentVersion: "v1.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	w.mu.Lock()
	err = w.saveStatusLocked(models.UpdateInstallStatus{State: "pending", TargetVersion: "v1.1.0"})
	w.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr()
	defer listener.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := w.ConfirmStartup(ctx, addr); err == nil || w.Status().State != "pending" {
		t.Fatal("unreachable service must remain unconfirmed")
	}
}
