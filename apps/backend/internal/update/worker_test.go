package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func response(body []byte) *http.Response {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body)), Header: make(http.Header)}
}

func TestModePersistenceAndNotify(t *testing.T) {
	dir := t.TempDir()
	var calls int
	cfg := Config{StatePath: filepath.Join(dir, "state.json"), BinaryPath: filepath.Join(dir, "binary"), CurrentVersion: "v1.0.0", Notify: func(_ context.Context, current, latest string) error {
		calls++
		if current != "v1.0.0" || latest != "v1.1.0" {
			t.Fatal(current, latest)
		}
		return nil
	}}
	w, err := NewWorker(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var releaseRequests int
	w.client = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		releaseRequests++
		return response([]byte(`{"tag_name":"v1.1.0"}`)), nil
	})}
	if err = w.Check(context.Background()); err != nil || calls != 0 || releaseRequests != 0 {
		t.Fatal("off checked or notified", err)
	}
	if err = w.SetMode(models.UpdateNotify); err != nil {
		t.Fatal(err)
	}
	if err = w.Check(context.Background()); err != nil || calls != 1 || releaseRequests != 1 {
		t.Fatal("notification failed", err)
	}
	w2, err := NewWorker(cfg)
	if err != nil || w2.Mode() != models.UpdateNotify {
		t.Fatal("mode not persisted", err)
	}
	if err = w2.SetMode("invalid"); err == nil || w2.Mode() != models.UpdateNotify {
		t.Fatal("invalid mode accepted")
	}
}

func TestAutoInstallOnlyValidAssetAndPreservesBinaryOnError(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "slave")
	if err := os.WriteFile(target, []byte("old"), 0755); err != nil {
		t.Fatal(err)
	}
	ready := filepath.Join(dir, "watchdog.ready")
	if err := os.WriteFile(ready, []byte("ready"), 0600); err != nil {
		t.Fatal(err)
	}
	w, err := NewWorker(Config{StatePath: filepath.Join(dir, "state"), BinaryPath: target, CurrentVersion: "v1.0.0", RecoveryReadyPath: ready})
	if err != nil {
		t.Fatal(err)
	}
	w.goos, w.arch = "linux", "amd64"
	if err := w.SetMode(models.UpdateAuto); err != nil {
		t.Fatal(err)
	}
	var restarts int
	w.restart = func(context.Context) error { restarts++; return nil }
	asset := []byte("invalid")
	manifest := []byte("bad  avari-slave-amd64\n")
	w.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case "https://api.github.com/repos/OstKost/avari-keys/releases/latest":
			return response([]byte(`{"tag_name":"v1.1.0","assets":[{"name":"avari-slave-amd64","browser_download_url":"https://github.com/OstKost/avari-keys/releases/download/v1.1.0/avari-slave-amd64"}]}`)), nil
		case "https://github.com/OstKost/avari-keys/releases/download/v1.1.0/SHA256SUMS":
			return response(manifest), nil
		case "https://github.com/OstKost/avari-keys/releases/download/v1.1.0/avari-slave-amd64":
			return response(asset), nil
		default:
			return nil, fmt.Errorf("unexpected update URL: %s", r.URL)
		}
	})}
	if err := w.Check(context.Background()); err == nil {
		t.Fatal("invalid asset accepted")
	}
	old, _ := os.ReadFile(target)
	if string(old) != "old" || restarts != 0 {
		t.Fatal("invalid asset changed binary")
	}
	asset = make([]byte, 64)
	copy(asset, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1})
	binary.LittleEndian.PutUint16(asset[16:], 2)
	binary.LittleEndian.PutUint16(asset[18:], 62)
	binary.LittleEndian.PutUint32(asset[20:], 1)
	binary.LittleEndian.PutUint16(asset[52:], 64)
	digest := sha256.Sum256(asset)
	manifest = []byte(hex.EncodeToString(digest[:]) + "  avari-slave-amd64\n")
	if err := w.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := w.Status(); got == nil || got.State != "pending" || got.TargetVersion != "v1.1.0" {
		t.Fatalf("update not marked pending: %+v", got)
	}
	got, _ := os.ReadFile(target)
	if !bytes.Equal(got, asset) || restarts != 1 {
		t.Fatal("binary not installed")
	}
	info, _ := os.Stat(target)
	if info.Mode().Perm() != 0755 {
		t.Fatal(fmt.Sprint(info.Mode()))
	}
	w.restart = func(context.Context) error { return fmt.Errorf("restart rejected") }
	w.mu.Lock()
	if err := w.saveStatusLocked(models.UpdateInstallStatus{State: "failed", TargetVersion: "v1.1.0"}); err != nil {
		t.Fatal(err)
	}
	w.mu.Unlock()
	if err := os.WriteFile(target, []byte("previous"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := w.Check(context.Background()); err == nil {
		t.Fatal("restart failure was ignored")
	}
	restored, _ := os.ReadFile(target)
	if string(restored) != "previous" {
		t.Fatalf("failed to restore previous binary: %q", restored)
	}
	if got := w.Status(); got == nil || got.State != "failed" {
		t.Fatalf("restart failure not recorded: %+v", got)
	}
}

func TestManifestRequiresOneValidMatchingEntry(t *testing.T) {
	data := []byte("binary")
	digest := sha256.Sum256(data)
	valid := []byte(hex.EncodeToString(digest[:]) + "  avari-slave-amd64\n")
	if !manifestHasDigest(valid, "avari-slave-amd64", data) {
		t.Fatal("valid manifest rejected")
	}
	for _, bad := range [][]byte{nil, []byte("invalid"), []byte(hex.EncodeToString(digest[:]) + "  other\n"), append(valid, valid...)} {
		if manifestHasDigest(bad, "avari-slave-amd64", data) {
			t.Fatalf("invalid manifest accepted: %q", bad)
		}
	}
	if manifestHasDigest(valid, "avari-slave-amd64", []byte("tampered")) {
		t.Fatal("checksum mismatch accepted")
	}
}

func TestAutoInstallAbortsWhenReadinessRemovedDuringDownload(t *testing.T) {
	dir := t.TempDir()
	state, binaryPath, ready := filepath.Join(dir, "state"), filepath.Join(dir, "slave"), filepath.Join(dir, "ready")
	if err := os.WriteFile(binaryPath, []byte("previous"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ready, []byte("ready"), 0600); err != nil {
		t.Fatal(err)
	}
	w, err := NewWorker(Config{StatePath: state, BinaryPath: binaryPath, CurrentVersion: "v1.0.0", RecoveryReadyPath: ready})
	if err != nil {
		t.Fatal(err)
	}
	w.goos, w.arch = "linux", "amd64"
	if err := w.SetMode(models.UpdateAuto); err != nil {
		t.Fatal(err)
	}
	asset := make([]byte, 64)
	copy(asset, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1})
	binary.LittleEndian.PutUint16(asset[16:], 2)
	binary.LittleEndian.PutUint16(asset[18:], 62)
	binary.LittleEndian.PutUint32(asset[20:], 1)
	binary.LittleEndian.PutUint16(asset[52:], 64)
	digest := sha256.Sum256(asset)
	manifest := []byte(hex.EncodeToString(digest[:]) + "  avari-slave-amd64\n")
	w.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.Contains(r.URL.Path, "/repos/"):
			return response([]byte(`{"tag_name":"v1.1.0","assets":[{"name":"avari-slave-amd64","browser_download_url":"https://github.com/OstKost/avari-keys/releases/download/v1.1.0/avari-slave-amd64"}]}`)), nil
		case strings.HasSuffix(r.URL.Path, "SHA256SUMS"):
			return response(manifest), nil
		default:
			if err := os.Remove(ready); err != nil {
				t.Fatal(err)
			}
			return response(asset), nil
		}
	})}
	if err := w.Check(context.Background()); err == nil {
		t.Fatal("update proceeded after readiness was withdrawn")
	}
	got, _ := os.ReadFile(binaryPath)
	if string(got) != "previous" {
		t.Fatalf("binary changed after readiness withdrawal: %q", got)
	}
	if _, err := os.Stat(w.backupPath()); !os.IsNotExist(err) {
		t.Fatal("backup written after readiness withdrawal")
	}
	if w.Status() != nil {
		t.Fatal("pending status written after readiness withdrawal")
	}
}

func TestUnconfirmedUpdatePreventsAnotherAutomaticInstall(t *testing.T) {
	w, err := NewWorker(Config{StatePath: filepath.Join(t.TempDir(), "state"), CurrentVersion: "v1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	w.goos, w.arch = "linux", "amd64"
	if err := w.SetMode(models.UpdateAuto); err != nil {
		t.Fatal(err)
	}
	w.mu.Lock()
	err = w.saveStatusLocked(models.UpdateInstallStatus{State: "pending", PreviousVersion: "v1.0.0", TargetVersion: "v1.1.0"})
	w.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	called := false
	w.client = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		called = true
		return nil, fmt.Errorf("unexpected request")
	})}
	if err := w.Check(context.Background()); err == nil || called {
		t.Fatal("unconfirmed update was retried")
	}
}
