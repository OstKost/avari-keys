package storage_test

import (
	"context"
	"errors"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/storage"
	"path/filepath"
	"sync"
	"testing"
)

func TestBootstrapNodeConcurrentConnections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nodes.db")
	a, err := storage.NewSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := storage.NewSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	req := models.AddNodeRequest{Name: "node", Type: "direct", APIURL: "https://node.example.test", APIKey: "key", PortProfile: "stealth_quic"}
	var wg sync.WaitGroup
	ids := make(chan int64, 20)
	errs := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			store := a
			if i%2 == 0 {
				store = b
			}
			n, err := store.BootstrapNode(context.Background(), req)
			if err != nil {
				errs <- err
				return
			}
			ids <- n.ID
		}(i)
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	var id int64
	count := 0
	for n := range ids {
		count++
		if id == 0 {
			id = n
		}
		if id != n {
			t.Fatal("duplicate identity")
		}
	}
	if count != 20 {
		t.Fatalf("only %d writes succeeded", count)
	}
	conflict := req
	conflict.APIKey = "other"
	if _, err := b.BootstrapNode(context.Background(), conflict); !errors.Is(err, storage.ErrNodeBootstrapConflict) {
		t.Fatalf("key conflict: %v", err)
	}
	conflict = req
	conflict.Name = "other"
	if _, err := b.BootstrapNode(context.Background(), conflict); !errors.Is(err, storage.ErrNodeBootstrapConflict) {
		t.Fatalf("URL conflict: %v", err)
	}
}
