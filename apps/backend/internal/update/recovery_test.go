package update

import (
	"context"
	"encoding/json"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestWaitForRecoveryHealthRetriesSlowStartAndRequiresExactVersion(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) < 4 {
			http.Error(w, "starting", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok","service":"avari-slave","version":"v1.2.3"}`))
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := waitForRecoveryHealth(ctx, server.URL, "v1.2.3"); err != nil {
		t.Fatal(err)
	}
	if calls.Load() < 4 {
		t.Fatalf("health retry did not wait for service, calls=%d", calls.Load())
	}
}

func TestWaitForRecoveryHealthTimesOutOnWrongVersion(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok","service":"avari-slave","version":"v0.0.1"}`))
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if err := waitForRecoveryHealth(ctx, server.URL, "v1.2.3"); err == nil {
		t.Fatal("wrong version accepted")
	}
}

func TestLockHolderProcessExitReleasesAdvisoryLock(t *testing.T) {
	path := os.Getenv("AVARI_UPDATE_LOCK_PATH")
	if path == "" {
		path = filepath.Join(t.TempDir(), "state")
	}
	if os.Getenv("AVARI_UPDATE_LOCK_HELPER") == "1" {
		lock, err := acquireRecoveryLock(path)
		if err != nil {
			os.Exit(2)
		}
		_ = lock
		os.Exit(0)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestLockHolderProcessExitReleasesAdvisoryLock$")
	cmd.Env = append(os.Environ(), "AVARI_UPDATE_LOCK_HELPER=1", "AVARI_UPDATE_LOCK_PATH="+path)
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	lock, err := acquireRecoveryLock(path)
	if err != nil {
		t.Fatalf("lock remained after process exit: %v", err)
	}
	releaseRecoveryLock(lock)
}

func TestRecoverExpiredRestoresBackupAndConfirmsHealth(t *testing.T) {
	dir := t.TempDir()
	state, binary := filepath.Join(dir, "mode"), filepath.Join(dir, "slave")
	if err := os.WriteFile(binary, []byte("new"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary+".update-backup", []byte("old"), 0700); err != nil {
		t.Fatal(err)
	}
	status := models.UpdateInstallStatus{State: "pending", PreviousVersion: "v1.0.0", TargetVersion: "v1.1.0", UpdatedAt: time.Now().Add(-10 * time.Minute)}
	data, _ := json.Marshal(status)
	if err := os.WriteFile(state+".status", data, 0600); err != nil {
		t.Fatal(err)
	}
	restarts := 0
	err := RecoverExpired(context.Background(), state, binary, time.Now(), func(context.Context) error { restarts++; return nil }, func(_ context.Context, v string) bool { return v == "v1.0.0" })
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(binary)
	if string(got) != "old" || restarts != 1 {
		t.Fatalf("restoration failed: %q, restarts %d", got, restarts)
	}
	var result models.UpdateInstallStatus
	raw, _ := os.ReadFile(state + ".status")
	_ = json.Unmarshal(raw, &result)
	if result.State != "failed" || result.TargetVersion != "v1.0.0" {
		t.Fatalf("recovery not persisted: %+v", result)
	}
}

func TestRecoverExpiredWaitsAndFailsClosed(t *testing.T) {
	dir := t.TempDir()
	state, binary := filepath.Join(dir, "mode"), filepath.Join(dir, "slave")
	_ = os.WriteFile(binary, []byte("new"), 0755)
	status := models.UpdateInstallStatus{State: "pending", PreviousVersion: "v1", TargetVersion: "v2", UpdatedAt: time.Now()}
	raw, _ := json.Marshal(status)
	_ = os.WriteFile(state+".status", raw, 0600)
	calls := 0
	if err := RecoverExpired(context.Background(), state, binary, time.Now(), func(context.Context) error { calls++; return nil }, func(context.Context, string) bool { return true }); err != nil || calls != 0 {
		t.Fatal("premature recovery", err)
	}
	if err := RecoverExpired(context.Background(), state, binary, time.Now().Add(10*time.Minute), func(context.Context) error { calls++; return nil }, func(context.Context, string) bool { return true }); err == nil {
		t.Fatal("missing backup accepted")
	}
	if calls != 0 {
		t.Fatal("restarted without durable backup")
	}
}
