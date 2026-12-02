package main

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
)

func TestCheckSlaves(t *testing.T) {
	var mu sync.Mutex
	calls := make(map[string]int)
	slave := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/health" {
			w.Write([]byte(`{"status":"ok","service":"avari-slave"}`))
			return
		}
		if r.Method != http.MethodGet || r.Header.Get("X-API-Key") != "test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		calls[r.URL.Path]++
		w.Write([]byte("{}"))
	}))
	defer slave.Close()
	path := filepath.Join(t.TempDir(), "master.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TABLE nodes (id INTEGER, type TEXT, api_url TEXT, api_key TEXT, is_active INTEGER)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO nodes VALUES (1, 'cascade', ?, 'test-key', 1), (2, 'direct', ?, 'test-key', 0)", slave.URL, slave.URL); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DB_PATH", path)
	t.Setenv("SLAVE_ROUTES_JSON", "")
	if err := checkSlaves(); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	for _, path := range []string{"/api/v1/stats", "/api/v1/firewall", "/api/v1/cascade/egress"} {
		if calls[path] != 1 {
			t.Errorf("%s: got %d calls, want 1", path, calls[path])
		}
	}
	mu.Unlock()

	if _, err := db.Exec("UPDATE nodes SET api_key = 'invalid' WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	if err := checkSlaves(); err == nil {
		t.Fatal("expected unauthorized Slave to fail the check")
	}

	slave.Close()
	if err := checkSlaves(); err == nil {
		t.Fatal("expected unreachable Slave to fail the check")
	}
}
