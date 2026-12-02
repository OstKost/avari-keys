package vless

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// The sidecar names and JSON format are shared with Server Gate's read-only
// migration verifier. Keep the lock file permanently; unlinking it can split locks.
const lockSuffix = ".writer-lock"
const fenceSuffix = ".writer-fence"

// Reserved for a future Gate migration transaction. Its presence always blocks
// cancellation, including when malformed or left by an interrupted operation.
const migrationJournalSuffix = ".migration-journal"

type fenceRecord struct {
	Version int    `json:"version"`
	SHA256  string `json:"sha256"`
}

func acquireWriterLock(ctx context.Context, configPath string) (*os.File, error) {
	file, err := os.OpenFile(configPath+lockSuffix, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return file, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			_ = file.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			_ = file.Close()
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

func releaseWriterLock(file *os.File) error {
	if file == nil {
		return nil
	}
	return errors.Join(syscall.Flock(int(file.Fd()), syscall.LOCK_UN), file.Close())
}

func syncParentDir(path string) error {
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func readFence(configPath string) (*fenceRecord, error) {
	path := configPath + fenceSuffix
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("invalid legacy VLESS writer fence permissions")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var record fenceRecord
	if json.Unmarshal(b, &record) != nil || record.Version != 1 || len(record.SHA256) != 64 {
		return nil, errors.New("invalid legacy VLESS writer fence")
	}
	if _, err := hex.DecodeString(record.SHA256); err != nil {
		return nil, errors.New("invalid legacy VLESS writer fence")
	}
	return &record, nil
}

func (s *Store) FenceLegacyWrites(ctx context.Context) (string, error) {
	lock, err := acquireWriterLock(ctx, s.File)
	if err != nil {
		return "", fmt.Errorf("legacy VLESS writer busy: %w", err)
	}
	defer releaseWriterLock(lock)
	raw, err := os.ReadFile(s.File)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(raw)
	if existing, fenceErr := readFence(s.File); fenceErr == nil {
		if existing.SHA256 != hex.EncodeToString(digest[:]) {
			return "", errors.New("legacy VLESS configuration changed after fence")
		}
		return existing.SHA256, nil
	} else if !os.IsNotExist(fenceErr) {
		return "", fenceErr
	}
	encoded, _ := json.Marshal(fenceRecord{Version: 1, SHA256: hex.EncodeToString(digest[:])})
	path := s.File + fenceSuffix
	tmp, err := os.CreateTemp(filepath.Dir(path), ".writer-fence-*")
	if err != nil {
		return "", err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err = tmp.Chmod(0600); err == nil {
		_, err = tmp.Write(append(encoded, '\n'))
	}
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	if err = os.Rename(name, path); err != nil {
		return "", err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	defer dir.Close()
	if err = dir.Sync(); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest[:]), nil
}

// CancelLegacyFence resumes legacy writes only when the exact fenced config is
// still present and no migration journal/intent exists. expectedSHA256 is also
// the idempotency key for retries after the marker was already removed.
func (s *Store) CancelLegacyFence(ctx context.Context, expectedSHA256 string) error {
	if len(expectedSHA256) != 64 {
		return errors.New("invalid expected legacy VLESS digest")
	}
	if _, err := hex.DecodeString(expectedSHA256); err != nil {
		return errors.New("invalid expected legacy VLESS digest")
	}
	lock, err := acquireWriterLock(ctx, s.File)
	if err != nil {
		return fmt.Errorf("legacy VLESS writer busy: %w", err)
	}
	defer releaseWriterLock(lock)
	if _, err := os.Lstat(s.File + migrationJournalSuffix); err == nil {
		return errors.New("legacy VLESS migration may have started")
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("cannot verify legacy VLESS migration state: %w", err)
	}
	raw, err := os.ReadFile(s.File)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(raw)
	if hex.EncodeToString(digest[:]) != expectedSHA256 {
		return errors.New("legacy VLESS configuration digest changed")
	}
	fence, err := readFence(s.File)
	if os.IsNotExist(err) {
		// A prior cancellation may have removed the marker before its response
		// reached the caller. Same source digest makes retry safe.
		return syncParentDir(s.File + fenceSuffix)
	}
	if err != nil {
		return fmt.Errorf("cannot verify legacy VLESS fence: %w", err)
	}
	if fence.SHA256 != expectedSHA256 {
		return errors.New("legacy VLESS fence identity changed")
	}
	if err := os.Remove(s.File + fenceSuffix); err != nil {
		return err
	}
	return syncParentDir(s.File + fenceSuffix)
}
