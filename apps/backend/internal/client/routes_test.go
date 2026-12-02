package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestCreateClientDoesNotRetryAfterAmbiguousDisconnect(t *testing.T) {
	var primaryCalls, backupCalls atomic.Int32
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryCalls.Add(1)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		_ = conn.Close()
	}))
	defer primary.Close()
	backup := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		backupCalls.Add(1)
	}))
	defer backup.Close()
	c := NewSlaveClient(primary.URL, "test-key")
	c.backup = &SlaveClient{baseURL: backup.URL, apiKey: "test-key", httpClient: backup.Client()}
	if _, err := c.CreateClient(context.Background(), "test-client", false); err == nil {
		t.Fatal("expected disconnect error")
	}
	if primaryCalls.Load() != 1 || backupCalls.Load() != 0 {
		t.Fatalf("unexpected calls: primary=%d backup=%d", primaryCalls.Load(), backupCalls.Load())
	}
}

func TestHealthUsesBackupOnlyOnTransportFailure(t *testing.T) {
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	backup := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer backup.Close()
	c := NewSlaveClient(primary.URL, "test-key")
	c.backup = &SlaveClient{baseURL: backup.URL, apiKey: "test-key", httpClient: backup.Client()}
	if health, err := c.CheckHealth(context.Background()); err == nil || health != nil {
		t.Fatal("HTTP authorization failure must not trigger fallback")
	}
	primary.Close()
	health, err := c.CheckHealth(context.Background())
	if err != nil || health == nil || health.Status != "ok" || !health.ViaBackup {
		t.Fatalf("expected successful authenticated backup: health=%+v err=%v", health, err)
	}
}

func TestHealthDoesNotMaskTLSFailureWithBackup(t *testing.T) {
	primary := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer primary.Close()
	var calls atomic.Int32
	backup := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); _, _ = w.Write([]byte(`{"status":"ok"}`)) }))
	defer backup.Close()
	c := NewSlaveClient(primary.URL, "key")
	c.backup = &SlaveClient{baseURL: backup.URL, apiKey: "key", httpClient: backup.Client()}
	_, err := c.CheckHealth(context.Background())
	if HealthFailureCategory(err) != "tls" || calls.Load() != 0 {
		t.Fatalf("TLS failure must be visible and not retried: %v, backup calls %d", err, calls.Load())
	}
}

func TestConfigureSlaveRoutesRejectsPlainHTTPBackup(t *testing.T) {
	err := ConfigureSlaveRoutes(`{"http://primary.example":{"backup_url":"http://backup.example"}}`)
	if err == nil {
		t.Fatal("expected plain HTTP backup to be rejected")
	}
}

func TestCreateClientDoesNotRetryOnTransportFailure(t *testing.T) {
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"client already exists"}`))
	}))
	backup := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"name":"test-client","config":"[Interface]","qr_code":"base64"}`))
	}))
	defer backup.Close()

	c := NewSlaveClient(primary.URL, "test-key")
	c.backup = &SlaveClient{baseURL: backup.URL, apiKey: "test-key", httpClient: backup.Client()}

	// 1. Primary returns HTTP 400 - must NOT fallback
	if resp, err := c.CreateClient(context.Background(), "test-client", false); err == nil || resp != nil {
		t.Fatal("HTTP application error must not trigger fallback")
	}

	// A transport failure may happen after the primary applied the request.
	primary.Close()
	if resp, err := c.CreateClient(context.Background(), "test-client", false); err == nil || resp != nil {
		t.Fatalf("creation must not be retried: resp=%+v err=%v", resp, err)
	}
}

func TestReadUsesBackupButMutationsDoNot(t *testing.T) {
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	primaryURL := primary.URL
	primary.Close() // immediately closed to simulate transport failure

	var getCalled, deleteCalled, restartCalled bool
	backup := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/clients/c1":
			if r.Method == http.MethodGet {
				getCalled = true
				_, _ = w.Write([]byte(`{"name":"c1","config":"[Interface]"}`))
			} else if r.Method == http.MethodDelete {
				deleteCalled = true
				w.WriteHeader(http.StatusOK)
			}
		case "/api/v1/restart":
			restartCalled = true
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer backup.Close()

	c := NewSlaveClient(primaryURL, "test-key")
	c.backup = &SlaveClient{baseURL: backup.URL, apiKey: "test-key", httpClient: backup.Client()}

	resp, err := c.GetClient(context.Background(), "c1")
	if err != nil || resp == nil || resp.Name != "c1" || !getCalled {
		t.Fatalf("GetClient failed via backup: resp=%+v err=%v", resp, err)
	}

	if err := c.DeleteClient(context.Background(), "c1"); err == nil || deleteCalled {
		t.Fatalf("DeleteClient must not retry: err=%v", err)
	}

	if err := c.Restart(context.Background()); err == nil || restartCalled {
		t.Fatalf("Restart must not retry: err=%v", err)
	}
}
