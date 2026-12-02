package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
)

func acquireRecoveryLock(path string) (*os.File, error) {
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		return nil, fmt.Errorf("update transition is locked: %w", err)
	}
	return lock, nil
}

func releaseRecoveryLock(lock *os.File) {
	if lock == nil {
		return
	}
	_ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	_ = lock.Close()
}

func readPersistedStatus(statePath string) (*models.UpdateInstallStatus, error) {
	data, err := os.ReadFile(statePath + ".status")
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var status models.UpdateInstallStatus
	if err := json.Unmarshal(data, &status); err != nil {
		return nil, err
	}
	if status.State != "pending" && status.State != "confirmed" && status.State != "failed" {
		return nil, errors.New("invalid persisted update status")
	}
	return &status, nil
}

// RecoverExpired restores the durable pre-update binary after its confirmation deadline.
func RecoverExpired(ctx context.Context, statePath, binaryPath string, now time.Time, restart func(context.Context) error, healthy func(context.Context, string) bool) error {
	lock, err := acquireRecoveryLock(statePath)
	if err != nil {
		return err
	}
	defer releaseRecoveryLock(lock)
	data, err := os.ReadFile(statePath + ".status")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var status models.UpdateInstallStatus
	if err = json.Unmarshal(data, &status); err != nil {
		return err
	}
	if status.State != "pending" {
		return nil
	}
	if now.Before(status.UpdatedAt.Add(5 * time.Minute)) {
		return nil
	}
	backupPath := binaryPath + ".update-backup"
	backup, err := os.ReadFile(backupPath)
	if err != nil {
		return fmt.Errorf("recovery backup unavailable: %w", err)
	}
	if restart == nil {
		return errors.New("recovery restart is not configured")
	}
	if err = writeAtomic(binaryPath, backup, 0755); err != nil {
		return fmt.Errorf("restore previous binary: %w", err)
	}
	if err = restart(ctx); err != nil {
		return fmt.Errorf("restart previous service: %w", err)
	}
	if healthy == nil || !healthy(ctx, status.PreviousVersion) {
		return errors.New("previous service health was not confirmed")
	}
	status.State, status.TargetVersion, status.PreviousVersion, status.UpdatedAt = "failed", status.PreviousVersion, "", now.UTC()
	encoded, err := json.Marshal(status)
	if err != nil {
		return err
	}
	if err = writeAtomic(statePath+".status", encoded, 0600); err != nil {
		return err
	}
	return os.Remove(backupPath)
}

func recoveryReady(helperPath string) error {
	info, err := os.Stat(helperPath)
	if err != nil {
		return fmt.Errorf("recovery helper unavailable: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return errors.New("recovery helper is not executable")
	}
	if info.Sys() != nil { /* ownership is enforced by installation as root */
	}
	if err := exec.Command("systemctl", "is-active", "--quiet", "avari-update-recovery.timer").Run(); err != nil {
		return fmt.Errorf("recovery timer is not active: %w", err)
	}
	return nil
}

func RunRecoveryHelper(ctx context.Context) error {
	statePath, binaryPath := os.Getenv("AVARI_UPDATE_STATE_PATH"), os.Getenv("AVARI_UPDATE_BINARY_PATH")
	if statePath == "" || binaryPath == "" {
		return errors.New("recovery paths not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	restart := func(ctx context.Context) error {
		service := os.Getenv("AVARI_UPDATE_SERVICE_NAME")
		if service == "" {
			service = "avari-slave.service"
		}
		if strings.ContainsAny(service, "/\\\x00 \t\n") {
			return errors.New("invalid recovery service name")
		}
		// A failed replacement may exhaust systemd's start limit before its
		// independent recovery helper gets a chance to restart the restored file.
		if err := exec.CommandContext(ctx, "systemctl", "reset-failed", service).Run(); err != nil {
			return fmt.Errorf("reset failed service state: %w", err)
		}
		return exec.CommandContext(ctx, "systemctl", "restart", service).Run()
	}
	healthy := func(ctx context.Context, version string) bool {
		healthURL := os.Getenv("AVARI_UPDATE_HEALTH_URL")
		if healthURL == "" {
			healthURL = "http://127.0.0.1:8081/health"
		}
		return waitForRecoveryHealth(ctx, healthURL, version) == nil
	}
	return RecoverExpired(ctx, statePath, binaryPath, time.Now(), restart, healthy)
}

func waitForRecoveryHealth(ctx context.Context, endpoint, expectedVersion string) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "http" {
		return errors.New("recovery health endpoint must be loopback HTTP")
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil || !ip.IsLoopback() {
		return errors.New("recovery health endpoint must use a loopback IP")
	}
	cli := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer cli.CloseIdleConnections()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	var lastErr error
	for {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if reqErr != nil {
			return reqErr
		}
		resp, callErr := cli.Do(req)
		if callErr == nil {
			var value models.HealthResponse
			decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&value)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK && decodeErr == nil && value.Status == "ok" && value.Service == "avari-slave" && value.Version == expectedVersion {
				return nil
			}
			lastErr = errors.New("recovery health has not reached the expected version")
		} else {
			lastErr = callErr
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("recovery health timeout: %w (last check: %v)", ctx.Err(), lastErr)
		case <-ticker.C:
		}
	}
}
