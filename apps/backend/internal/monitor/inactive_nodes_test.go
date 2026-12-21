package monitor_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/monitor"
)

func TestDashboardExcludesInactiveNodes(t *testing.T) {
	slave := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health", "/api/v1/health":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok","service":"avari-slave","version":"v0.2.0"}`))
		case "/api/v1/stats":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"active_peers":0,"total_rx":0,"total_tx":0,"peers":{}}`))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer slave.Close()

	store, cleanup := setupTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	active, err := store.CreateNode(ctx, "Active", "direct", "DEU", "https://provider.example.test", slave.URL, "key", false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	inactive, err := store.CreateNode(ctx, "Inactive", "direct", "NLD", "https://provider.example.test", "http://127.0.0.1:1", "key", false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetNodeActive(ctx, inactive.ID, false); err != nil {
		t.Fatal(err)
	}

	checker := monitor.NewHealthChecker(monitor.Config{Storage: store, Timeout: 200 * time.Millisecond})
	checker.CollectTelemetry(ctx)
	dash := checker.GetLatestDashboardStats(ctx)
	if dash == nil {
		t.Fatal("dashboard is nil")
	}
	if dash.TotalNodes != 1 || dash.OnlineNodes != 1 || dash.SystemStatus != "operational" {
		t.Fatalf("unexpected dashboard summary: total=%d online=%d status=%s", dash.TotalNodes, dash.OnlineNodes, dash.SystemStatus)
	}
	if len(dash.Nodes) != 1 || dash.Nodes[0].ID != active.ID {
		t.Fatalf("unexpected dashboard nodes: %+v", dash.Nodes)
	}
}
