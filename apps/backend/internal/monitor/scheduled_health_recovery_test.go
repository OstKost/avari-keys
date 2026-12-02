package monitor_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/monitor"
)

func waitNodeAPI(t *testing.T, checker *monitor.HealthChecker, name string, after time.Time) time.Time {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		nodes, err := checker.CheckAllNodes(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range nodes {
			if n.Name == name && n.APIStatus.State == "available" && n.APIStatus.CheckedAt.After(after) {
				return n.APIStatus.CheckedAt
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("node %s did not publish a fresh API sample", name)
	return time.Time{}
}

func TestHealthPublishedBeforeSlowTelemetry(t *testing.T) {
	telemetryStarted := make(chan struct{}, 1)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			_, _ = w.Write([]byte(`{"status":"ok","awg_available":true}`))
			return
		}
		select {
		case telemetryStarted <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		_, _ = w.Write([]byte(`{"peers":{}}`))
	}))
	defer srv.Close()
	store, cleanup := setupTestStorage(t)
	defer cleanup()
	if _, err := store.CreateNode(context.Background(), "probe", "direct", "DEU", "", srv.URL, "key", true, false, false); err != nil {
		t.Fatal(err)
	}
	checker := monitor.NewHealthChecker(monitor.Config{Storage: store, Interval: 80 * time.Millisecond, Timeout: 2 * time.Second})
	checker.Start(context.Background())
	defer func() { close(release); checker.Stop() }()
	select {
	case <-telemetryStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("telemetry did not block")
	}
	waitNodeAPI(t, checker, "probe", time.Time{})
}

func TestScheduledHealthContinuesWhileTelemetryOrDiagnosticsBlocked(t *testing.T) {
	for _, tc := range []struct {
		path     string
		nodeType string
	}{
		{path: "/api/v1/stats", nodeType: "direct"},
		{path: "/api/v1/cascade/egress", nodeType: "cascade"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			blocked := make(chan struct{}, 1)
			release := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/health" {
					_, _ = w.Write([]byte(`{"status":"ok","awg_available":true}`))
					return
				}
				if r.URL.Path == tc.path {
					select {
					case blocked <- struct{}{}:
					default:
					}
					select {
					case <-release:
					case <-r.Context().Done():
						return
					}
				}
				_, _ = w.Write([]byte(`{"status":"ok","peers":{},"egress":{}}`))
			}))
			defer srv.Close()
			store, cleanup := setupTestStorage(t)
			defer cleanup()
			if _, err := store.CreateNode(context.Background(), "probe", tc.nodeType, "DEU", "", srv.URL, "key", true, false, false); err != nil {
				t.Fatal(err)
			}
			checker := monitor.NewHealthChecker(monitor.Config{Storage: store, Interval: 80 * time.Millisecond, Timeout: 2 * time.Second})
			checker.Start(context.Background())
			defer func() { close(release); checker.Stop() }()
			select {
			case <-blocked:
			case <-time.After(2 * time.Second):
				t.Fatal("diagnostic did not block")
			}
			first := waitNodeAPI(t, checker, "probe", time.Time{})
			waitNodeAPI(t, checker, "probe", first)
		})
	}
}

func TestScheduledHealthyNodeContinuesWhileAnotherHealthTimesOut(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer slow.Close()
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"status":"ok"}`)) }))
	defer fast.Close()
	store, cleanup := setupTestStorage(t)
	defer cleanup()
	for _, n := range []struct{ name, url string }{{"slow", slow.URL}, {"fast", fast.URL}} {
		if _, err := store.CreateNode(context.Background(), n.name, "direct", "DEU", "", n.url, "key", true, false, false); err != nil {
			t.Fatal(err)
		}
	}
	checker := monitor.NewHealthChecker(monitor.Config{Storage: store, Interval: 80 * time.Millisecond, Timeout: 2 * time.Second})
	checker.Start(context.Background())
	defer func() { close(release); checker.Stop() }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("slow request did not start")
	}
	first := waitNodeAPI(t, checker, "fast", time.Time{})
	waitNodeAPI(t, checker, "fast", first)
}
