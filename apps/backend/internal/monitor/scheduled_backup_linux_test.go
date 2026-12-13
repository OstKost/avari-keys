//go:build linux

package monitor_test

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/client"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/monitor"
)

const scheduledBackupHelperEnv = "AVARI_SCHEDULED_BACKUP_HELPER"

func TestLinuxScheduledBackupAndIsolation(t *testing.T) {
	if os.Getenv(scheduledBackupHelperEnv) == "1" {
		runScheduledBackupHelper(t)
		return
	}
	backupDown := filepath.Join(t.TempDir(), "backup-down")
	backup := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := os.Stat(backupDown); err == nil {
			http.Error(w, "backup offline", http.StatusServiceUnavailable)
			return
		}
		if r.URL.Path != "/health" || r.Header.Get("X-API-Key") != "key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok","awg_available":true}`))
	}))
	defer backup.Close()
	cert, err := x509.ParseCertificate(backup.TLS.Certificates[0].Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	pemPath := filepath.Join(t.TempDir(), "httptest-ca.pem")
	if err := os.WriteFile(pemPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	primaryDown := filepath.Join(t.TempDir(), "primary-down")
	primary := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, e := os.Stat(primaryDown); e == nil {
			hj, ok := w.(http.Hijacker)
			if !ok {
				http.Error(w, "hijacking unsupported", 500)
				return
			}
			conn, _, err := hj.Hijack()
			if err != nil {
				http.Error(w, "hijack failed", 500)
				return
			}
			_ = conn.Close()
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok","awg_available":true}`))
	}))
	defer primary.Close()
	primaryURL := primary.URL
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok","awg_available":true}`))
	}))
	defer fast.Close()
	route, _ := json.Marshal(map[string]any{primaryURL: map[string]string{"backup_url": backup.URL}})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLinuxScheduledBackupAndIsolation$", "-test.count=1")
	cmd.Env = append(os.Environ(), scheduledBackupHelperEnv+"=1", "SSL_CERT_FILE="+pemPath, "AVARI_PRIMARY_URL="+primaryURL, "AVARI_FAST_URL="+fast.URL, "AVARI_ROUTES_JSON="+string(route), "AVARI_BACKUP_DOWN_FILE="+backupDown, "AVARI_PRIMARY_DOWN_FILE="+primaryDown)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Linux helper failed: %v\n%s", err, output)
	}
}

func runScheduledBackupHelper(t *testing.T) {
	store, cleanup := setupTestStorage(t)
	defer cleanup()
	primary, fast := os.Getenv("AVARI_PRIMARY_URL"), os.Getenv("AVARI_FAST_URL")
	for _, n := range []struct{ name, url string }{{"fallback", primary}, {"healthy", fast}} {
		if _, err := store.CreateNode(context.Background(), n.name, "direct", "DEU", "", n.url, "key", true, false, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := client.ConfigureSlaveRoutes(os.Getenv("AVARI_ROUTES_JSON")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.ConfigureSlaveRoutes(`{}`) })
	checker := monitor.NewHealthChecker(monitor.Config{Storage: store, Interval: 80 * time.Millisecond, Timeout: time.Second, FailureThreshold: 1})
	checker.Start(context.Background())
	defer checker.Stop()
	wait := func(name, state string, after time.Time) time.Time {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			nodes, err := checker.CheckAllNodes(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			for _, n := range nodes {
				if n.Name == name && n.APIStatus.State == state && n.APIStatus.CheckedAt.After(after) {
					return n.APIStatus.CheckedAt
				}
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("no fresh %s API sample for %s", state, name)
		return time.Time{}
	}

	primaryAt := wait("fallback", "available", time.Time{})
	if err := os.WriteFile(os.Getenv("AVARI_PRIMARY_DOWN_FILE"), []byte("offline"), 0600); err != nil {
		t.Fatal(err)
	}
	backupAt := wait("fallback", "backup", primaryAt)
	healthyAt := wait("healthy", "available", time.Time{})
	if err := os.WriteFile(os.Getenv("AVARI_BACKUP_DOWN_FILE"), []byte("offline"), 0600); err != nil {
		t.Fatal(err)
	}
	unavailableAt := wait("fallback", "unavailable", backupAt)
	firstHealthy := wait("healthy", "available", healthyAt)
	secondHealthy := wait("healthy", "available", firstHealthy)
	if unavailableAt.IsZero() || !secondHealthy.After(firstHealthy) {
		t.Fatalf("missing isolation samples: unavailable=%v healthy=%v,%v", unavailableAt, firstHealthy, secondHealthy)
	}
	if err := os.Remove(os.Getenv("AVARI_BACKUP_DOWN_FILE")); err != nil {
		t.Fatal(err)
	}
	restoredBackupAt := wait("fallback", "backup", unavailableAt)
	if err := os.Remove(os.Getenv("AVARI_PRIMARY_DOWN_FILE")); err != nil {
		t.Fatal(err)
	}
	wait("fallback", "available", restoredBackupAt)
}
