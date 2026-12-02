package vless

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRestartFailureRollsBackRevocation(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	store := New("direct.example.org")
	store.File = filepath.Join(t.TempDir(), "config.json")
	var ib inbound
	ib.Protocol = "vless"
	ib.Port = listener.Addr().(*net.TCPAddr).Port
	ib.Stream.Security = "reality"
	ib.Stream.Reality.PrivateKey = base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	ib.Stream.Reality.Names = []string{"example.org"}
	ib.Stream.Reality.IDs = []string{"ab"}
	cfg := configuration{Inbounds: []inbound{ib}}
	raw, _ := json.Marshal(cfg)
	if err := os.WriteFile(store.File, raw, 0600); err != nil {
		t.Fatal(err)
	}
	fail := false
	store.run = func(ctx context.Context, command string, args ...string) error {
		if fail && args[0] == "restart" {
			fail = false
			return errors.New("restart failed")
		}
		return nil
	}
	ctx := context.Background()
	created, err := store.Manage(ctx, "POST", "first")
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(store.File)
	if err != nil {
		t.Fatal(err)
	}
	fail = true
	if _, err = store.Manage(ctx, "DELETE", "first"); err == nil {
		t.Fatal("expected restart error")
	}
	after, err := os.ReadFile(store.File)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("rollback lost prior config")
	}
	reopened := New(store.Host)
	reopened.File = store.File
	existing, err := reopened.Manage(ctx, "GET", "first")
	if err != nil || existing.VPNURI != created.VPNURI {
		t.Fatal("credential did not survive restart")
	}
	if _, err = store.Manage(ctx, "DELETE", "first"); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Manage(ctx, "GET", "first"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("revoked credential present")
	}
}

func newTestStore(t *testing.T) (*Store, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	store := New("direct.example.org")
	store.File = filepath.Join(t.TempDir(), "legacy.json")
	var ib inbound
	ib.Protocol = "vless"
	ib.Port = listener.Addr().(*net.TCPAddr).Port
	ib.Stream.Security = "reality"
	ib.Stream.Reality.PrivateKey = base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	ib.Stream.Reality.Names = []string{"example.org"}
	ib.Stream.Reality.IDs = []string{"ab"}
	raw, _ := json.Marshal(configuration{Inbounds: []inbound{ib}})
	if err := os.WriteFile(store.File, raw, 0600); err != nil {
		t.Fatal(err)
	}
	store.run = func(context.Context, string, ...string) error { return nil }
	return store, func() { _ = listener.Close() }
}

func TestLegacyWriterFenceRejectsWritesAfterRestart(t *testing.T) {
	store, closeListener := newTestStore(t)
	defer closeListener()
	if _, err := store.Manage(context.Background(), "POST", "before-fence"); err != nil {
		t.Fatal(err)
	}
	digest, err := store.FenceLegacyWrites(context.Background())
	if err != nil || len(digest) != 64 {
		t.Fatalf("fence failed: %q %v", digest, err)
	}
	info, err := os.Stat(store.File + fenceSuffix)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("fence is not durable/private: %v %v", info, err)
	}
	reopened := New(store.Host)
	reopened.File = store.File
	for _, target := range []*Store{store, reopened} {
		if _, err := target.Manage(context.Background(), "POST", "after-fence"); err == nil {
			t.Fatal("write accepted after fence")
		}
		if _, err := target.Manage(context.Background(), "DELETE", "before-fence"); err == nil {
			t.Fatal("delete accepted after fence")
		}
	}
	items, err := reopened.List()
	if err != nil || len(items) != 1 || items[0].Name != "before-fence" {
		t.Fatalf("fenced config changed: %+v %v", items, err)
	}
}

func TestLegacyWriterWaitsForActiveWriterLock(t *testing.T) {
	store, closeListener := newTestStore(t)
	defer closeListener()
	other := New(store.Host)
	other.File = store.File
	other.run = store.run
	started, release := make(chan struct{}), make(chan struct{})
	store.run = func(ctx context.Context, command string, args ...string) error {
		if args[0] == "restart" {
			close(started)
			<-release
		}
		return nil
	}
	finished := make(chan error, 1)
	go func() { _, err := store.Manage(context.Background(), "POST", "active"); finished <- err }()
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	if _, err := other.Manage(ctx, "POST", "blocked"); err == nil {
		t.Fatal("writer did not wait for active lock")
	}
	close(release)
	if err := <-finished; err != nil {
		t.Fatalf("active writer failed: %v", err)
	}
	if _, err := other.Manage(context.Background(), "POST", "after-release"); err != nil {
		t.Fatalf("writer did not proceed after lock release: %v", err)
	}
}

func TestLegacyWriterFenceCannotBeRefreshedAfterExternalChange(t *testing.T) {
	store, closeListener := newTestStore(t)
	defer closeListener()
	if _, err := store.FenceLegacyWrites(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.File, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.FenceLegacyWrites(context.Background()); err == nil {
		t.Fatal("fence silently blessed a post-fence config change")
	}
}

func TestCancelLegacyFenceAndResumeCRUD(t *testing.T) {
	store, closeListener := newTestStore(t)
	defer closeListener()
	digest, err := store.FenceLegacyWrites(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CancelLegacyFence(context.Background(), digest); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.File + fenceSuffix); !os.IsNotExist(err) {
		t.Fatalf("fence remains: %v", err)
	}
	// Retrying after a process restart/unknown HTTP result is idempotent while
	// the protected config identity remains the expected one.
	reopened := New(store.Host)
	reopened.File = store.File
	if err := reopened.CancelLegacyFence(context.Background(), digest); err != nil {
		t.Fatalf("retry after restart failed: %v", err)
	}
	if _, err := store.Manage(context.Background(), "POST", "resumed"); err != nil {
		t.Fatalf("CRUD did not resume: %v", err)
	}
}

func TestCancelLegacyFenceFailsClosedForStaleDigestJournalAndWriter(t *testing.T) {
	t.Run("stale digest", func(t *testing.T) {
		store, closeListener := newTestStore(t)
		defer closeListener()
		digest, err := store.FenceLegacyWrites(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(store.File, []byte(`{}`), 0600); err != nil {
			t.Fatal(err)
		}
		if err := store.CancelLegacyFence(context.Background(), digest); err == nil {
			t.Fatal("stale digest accepted")
		}
		if _, err := os.Stat(store.File + fenceSuffix); err != nil {
			t.Fatal("stale cancellation removed marker")
		}
	})
	t.Run("journal", func(t *testing.T) {
		store, closeListener := newTestStore(t)
		defer closeListener()
		digest, err := store.FenceLegacyWrites(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(store.File+migrationJournalSuffix, []byte("ambiguous"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := store.CancelLegacyFence(context.Background(), digest); err == nil {
			t.Fatal("cancellation allowed with journal")
		}
		if _, err := os.Stat(store.File + fenceSuffix); err != nil {
			t.Fatal("journal cancellation removed marker")
		}
	})
	t.Run("active writer", func(t *testing.T) {
		store, closeListener := newTestStore(t)
		defer closeListener()
		digest, err := store.FenceLegacyWrites(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		lock, err := acquireWriterLock(context.Background(), store.File)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
		defer cancel()
		if err := store.CancelLegacyFence(ctx, digest); err == nil {
			t.Fatal("cancellation passed active writer")
		}
		if err := releaseWriterLock(lock); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(store.File + fenceSuffix); err != nil {
			t.Fatal("busy cancellation removed marker")
		}
	})
}
