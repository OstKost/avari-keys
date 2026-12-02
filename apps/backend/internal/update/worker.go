package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/elf"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
)

const releaseURL = "https://api.github.com/repos/OstKost/avari-keys-mvp/releases/latest"
const maxBinarySize = 100 << 20

type release struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

type Worker struct {
	mu                                         sync.Mutex
	mode                                       models.UpdateMode
	statePath, binaryPath, current, arch, goos string
	recoveryReadyPath                          string
	client                                     *http.Client
	latestURL                                  string
	notify                                     func(context.Context, string, string) error
	restart                                    func(context.Context) error
	status                                     *models.UpdateInstallStatus
}

type Config struct {
	StatePath, BinaryPath, CurrentVersion string
	RecoveryReadyPath                     string
	Notify                                func(context.Context, string, string) error
}

func NewWorker(cfg Config) (*Worker, error) {
	w := &Worker{mode: models.UpdateOff, statePath: cfg.StatePath, binaryPath: cfg.BinaryPath, recoveryReadyPath: cfg.RecoveryReadyPath, current: cfg.CurrentVersion, arch: runtime.GOARCH, goos: runtime.GOOS, latestURL: releaseURL, notify: cfg.Notify, client: &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || req.URL.Scheme != "https" || (req.URL.Hostname() != "github.com" && !strings.HasSuffix(req.URL.Hostname(), ".githubusercontent.com")) {
			return errors.New("untrusted release redirect")
		}
		return nil
	}}}
	w.restart = func(ctx context.Context) error {
		return exec.CommandContext(ctx, "systemctl", "--no-block", "restart", "avari-slave.service").Run()
	}
	data, err := os.ReadFile(w.statePath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read update mode: %w", err)
	}
	if err == nil {
		var v models.UpdateModeRequest
		if json.Unmarshal(data, &v) != nil || !v.Mode.Valid() {
			return nil, errors.New("invalid persisted update mode")
		}
		w.mode = v.Mode
	}
	statusData, statusErr := os.ReadFile(w.statusPath())
	if statusErr != nil && !errors.Is(statusErr, os.ErrNotExist) {
		return nil, fmt.Errorf("read update status: %w", statusErr)
	}
	if statusErr == nil {
		var status models.UpdateInstallStatus
		if json.Unmarshal(statusData, &status) != nil || (status.State != "pending" && status.State != "confirmed" && status.State != "failed") {
			return nil, errors.New("invalid persisted update status")
		}
		w.status = &status
	}
	return w, nil
}

func (w *Worker) statusPath() string { return w.statePath + ".status" }
func (w *Worker) backupPath() string { return w.binaryPath + ".update-backup" }

func (w *Worker) Status() *models.UpdateInstallStatus {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.status == nil {
		return nil
	}
	copy := *w.status
	return &copy
}

func (w *Worker) saveStatusLocked(status models.UpdateInstallStatus) error {
	status.UpdatedAt = time.Now().UTC()
	data, err := json.Marshal(status)
	if err != nil {
		return err
	}
	if err := writeAtomic(w.statusPath(), data, 0600); err != nil {
		return err
	}
	w.status = &status
	return nil
}

func (w *Worker) Mode() models.UpdateMode { w.mu.Lock(); defer w.mu.Unlock(); return w.mode }

func (w *Worker) SetMode(mode models.UpdateMode) error {
	if !mode.Valid() {
		return errors.New("invalid update mode")
	}
	if mode == models.UpdateNotify && w.notify == nil {
		return errors.New("master notification is not configured")
	}
	if mode == models.UpdateAuto && (w.goos != "linux" || (w.arch != "amd64" && w.arch != "arm64")) {
		return errors.New("automatic update unsupported on this platform")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	data, _ := json.Marshal(models.UpdateModeRequest{Mode: mode})
	if err := writeAtomic(w.statePath, data, 0600); err != nil {
		return err
	}
	w.mode = mode
	return nil
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".avari-update-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(mode); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Run checks at 03:00 local time with up to 30 minutes jitter, then daily.
func (w *Worker) Run(ctx context.Context) {
	for {
		now := time.Now()
		next := time.Date(now.Year(), now.Month(), now.Day(), 3, 0, 0, 0, now.Location())
		if !next.After(now) {
			next = next.AddDate(0, 0, 1)
		}
		next = next.Add(time.Duration(rand.Int63n(int64(30 * time.Minute))))
		timer := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		// Errors are intentionally not logged verbatim: URLs may contain credentials.
		if err := w.Check(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "[UPDATE] release check or update failed")
		}
	}
}

func (w *Worker) Check(ctx context.Context) error {
	mode := w.Mode()
	if mode == models.UpdateOff {
		return nil
	}
	if status := w.Status(); mode == models.UpdateAuto && status != nil && status.State == "pending" && status.TargetVersion != w.current {
		return errors.New("previous update has not been confirmed")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, w.latestURL, nil)
	if err != nil {
		return err
	}
	resp, err := w.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("release status %d", resp.StatusCode)
	}
	var rel release
	if err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return err
	}
	cmp, err := CompareVersions(rel.TagName, w.current)
	if err != nil || cmp <= 0 {
		return err
	}
	if mode == models.UpdateNotify {
		if w.notify == nil {
			return errors.New("master notification is not configured")
		}
		if w.Mode() != mode {
			return nil
		}
		return w.notify(ctx, w.current, rel.TagName)
	}
	if w.goos != "linux" || (w.arch != "amd64" && w.arch != "arm64") {
		return errors.New("automatic update unsupported on this platform")
	}
	if w.recoveryReadyPath == "" {
		return errors.New("automatic update recovery watchdog is not configured")
	}
	if _, err := os.Stat(w.recoveryReadyPath); err != nil {
		return fmt.Errorf("automatic update recovery watchdog is not ready: %w", err)
	}
	manifestName := "SHA256SUMS"
	manifestURL := "https://github.com/OstKost/avari-keys-mvp/releases/download/" + rel.TagName + "/" + manifestName
	manifestReq, err := http.NewRequestWithContext(ctx, http.MethodGet, manifestURL, nil)
	if err != nil {
		return err
	}
	manifestResp, err := w.client.Do(manifestReq)
	if err != nil {
		return err
	}
	manifest, readErr := io.ReadAll(io.LimitReader(manifestResp.Body, 64<<10+1))
	manifestResp.Body.Close()
	if readErr != nil {
		return readErr
	}
	if manifestResp.StatusCode != http.StatusOK || len(manifest) > 64<<10 {
		return errors.New("release checksum manifest unavailable or too large")
	}
	name := "avari-slave-" + w.arch
	asset := ""
	for _, a := range rel.Assets {
		if a.Name == name {
			asset = a.URL
			break
		}
	}
	u, err := url.Parse(asset)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "/OstKost/avari-keys-mvp/releases/download/"+rel.TagName+"/"+name {
		return errors.New("invalid release asset")
	}
	req, err = http.NewRequestWithContext(ctx, http.MethodGet, asset, nil)
	if err != nil {
		return err
	}
	resp, err = w.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("asset status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBinarySize+1))
	if err != nil {
		return err
	}
	if len(data) == 0 || len(data) > maxBinarySize {
		return errors.New("invalid binary size")
	}
	if !manifestHasDigest(manifest, name, data) {
		return errors.New("release asset checksum mismatch or missing")
	}
	binary, err := elf.NewFile(bytes.NewReader(data))
	if err != nil {
		return errors.New("release asset is not an ELF binary")
	}
	want := elf.EM_X86_64
	if w.arch == "arm64" {
		want = elf.EM_AARCH64
	}
	if binary.Machine != want || (binary.Type != elf.ET_EXEC && binary.Type != elf.ET_DYN) {
		return errors.New("release asset has the wrong architecture or type")
	}
	transitionLock, err := acquireRecoveryLock(w.statePath)
	if err != nil {
		return err
	}
	defer releaseRecoveryLock(transitionLock)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.mode != models.UpdateAuto {
		return nil
	}
	if _, err := os.Stat(w.recoveryReadyPath); err != nil {
		return fmt.Errorf("automatic update recovery watchdog is no longer ready: %w", err)
	}
	persistedStatus, err := readPersistedStatus(w.statePath)
	if err != nil {
		return fmt.Errorf("read current update status: %w", err)
	}
	if persistedStatus != nil && persistedStatus.State == "pending" {
		return errors.New("an update recovery is already pending")
	}
	previous, err := os.ReadFile(w.binaryPath)
	if err != nil {
		return fmt.Errorf("read current binary: %w", err)
	}
	if err = writeAtomic(w.backupPath(), previous, 0700); err != nil {
		return fmt.Errorf("persist rollback binary: %w", err)
	}
	status := models.UpdateInstallStatus{State: "pending", PreviousVersion: w.current, TargetVersion: rel.TagName}
	if err = w.saveStatusLocked(status); err != nil {
		return fmt.Errorf("save pending update: %w", err)
	}
	if err = writeAtomic(w.binaryPath, data, 0755); err != nil {
		status.State = "failed"
		if statusErr := w.saveStatusLocked(status); statusErr != nil {
			return errors.Join(err, statusErr)
		}
		return err
	}
	if err = w.restart(ctx); err != nil {
		backup, backupErr := os.ReadFile(w.backupPath())
		if backupErr != nil {
			return errors.Join(err, fmt.Errorf("read rollback backup: %w", backupErr))
		}
		if rollbackErr := writeAtomic(w.binaryPath, backup, 0755); rollbackErr != nil {
			return errors.Join(err, fmt.Errorf("restore previous binary: %w", rollbackErr))
		}
		status.State = "failed"
		if statusErr := w.saveStatusLocked(status); statusErr != nil {
			return errors.Join(err, statusErr)
		}
		_ = os.Remove(w.backupPath())
		return err
	}
	return nil
}

func manifestHasDigest(manifest []byte, name string, data []byte) bool {
	var found string
	count := 0
	for _, line := range strings.Split(strings.TrimSuffix(string(manifest), "\n"), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || len(fields[0]) != sha256.Size*2 {
			return false
		}
		if _, err := hex.DecodeString(fields[0]); err != nil {
			return false
		}
		file := strings.TrimPrefix(fields[1], "*")
		if file == name {
			found = strings.ToLower(fields[0])
			count++
		}
	}
	if count != 1 {
		return false
	}
	digest := sha256.Sum256(data)
	return found == hex.EncodeToString(digest[:])
}
