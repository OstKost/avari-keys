package monitor_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/monitor"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/storage"
)

func TestMasterConsumesFreshGatewayProbeSamplesAfterTargetChange(t *testing.T) {
	t.Setenv("NETWORK_PROBE_TARGETS", "[]")
	firstIP, nextIP := "192.0.2.10", "192.0.2.11"
	var cycle int
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			_, _ = w.Write([]byte(`{"status":"ok"}`))
			return
		}
		if r.URL.Path == "/api/v1/network/probes" {
			cycle++
			ip := firstIP
			if cycle > 1 {
				ip = nextIP
			}
			stamp := time.Now().UTC().Add(time.Duration(cycle) * time.Millisecond)
			sample := models.NetworkProbe{NodeID: 1, Source: "S0", StatusDetail: models.StatusDetail{State: "green", CheckedAt: stamp}, Checks: []models.ProbeCheck{{Kind: "dns", Target: "gateway.example.test", OK: true}, {Kind: "ip_icmp", Target: ip, OK: true}, {Kind: "ip_tcp", Target: ip + ":443", OK: true}}}
			_ = json.NewEncoder(w).Encode([]models.NetworkProbe{sample})
			return
		}
		_, _ = w.Write([]byte(`{"peers":{},"egress":{}}`))
	}))
	defer gateway.Close()
	store, err := storage.NewSQLiteStorage(filepath.Join(t.TempDir(), "network-probe-contract.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	node, err := store.CreateNode(context.Background(), "gateway", "cascade", "DEU", "", gateway.URL, "key", true, false, false)
	if err != nil {
		t.Fatal(err)
	}
	checker := monitor.NewHealthChecker(monitor.Config{Storage: store, Timeout: time.Second})
	wait := func(after time.Time) *models.NodeDetailResponse {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			detail, err := checker.DiagnoseNode(context.Background(), node.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(detail.NetworkProbes) == 1 && detail.NetworkProbes[0].CheckedAt.After(after) {
				return detail
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("Master did not consume fresh gateway sample")
		return nil
	}
	first := wait(time.Time{})
	assertProbeContract(t, first, firstIP)
	second := wait(first.NetworkProbes[0].CheckedAt)
	assertProbeContract(t, second, nextIP)
	if !second.NetworkProbes[0].CheckedAt.After(first.NetworkProbes[0].CheckedAt) {
		t.Fatalf("checked_at did not advance: %v <= %v", second.NetworkProbes[0].CheckedAt, first.NetworkProbes[0].CheckedAt)
	}
	if second.NetworkProbes[0].Source != "S0" {
		t.Fatalf("source = %q, want S0", second.NetworkProbes[0].Source)
	}
	for _, check := range second.NetworkProbes[0].Checks {
		if check.Kind == "ip_icmp" && check.Target != nextIP {
			t.Fatalf("ICMP retained old target: %q", check.Target)
		}
		if check.Kind == "ip_tcp" && check.Target != nextIP+":443" {
			t.Fatalf("TCP retained old target: %q", check.Target)
		}
	}
}

func assertProbeContract(t *testing.T, detail *models.NodeDetailResponse, wantIP string) {
	t.Helper()
	if detail.APIStatus.State != "available" || detail.APIStatus.CheckedAt.IsZero() || detail.ServerStatus.State != "yellow" {
		t.Fatalf("diagnostics confused API availability with VPN service health: API=%+v server=%+v", detail.APIStatus, detail.ServerStatus)
	}
	if len(detail.NetworkProbes) != 1 {
		t.Fatalf("got %d probes", len(detail.NetworkProbes))
	}
	sample := detail.NetworkProbes[0]
	if sample.Source != "S0" || sample.CheckedAt.IsZero() {
		t.Fatalf("missing source/timestamp: %+v", sample)
	}
	if sample.Checks[1].Target != wantIP || sample.Checks[2].Target != wantIP+":443" {
		t.Fatalf("probe targets not tied to sample DNS answer %s: %+v", wantIP, sample.Checks)
	}
}
