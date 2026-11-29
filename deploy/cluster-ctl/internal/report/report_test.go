package report

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/conflict"
	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/probe"
)

func TestRenderJSONAndTerminal(t *testing.T) {
	rep := &conflict.AnalysisReport{
		OverallStatus: "WARNINGS",
		TotalIssues:   1,
		WarningCount:  1,
		Issues: []conflict.Issue{
			{
				Code:           "caddy_quic_port_clash",
				Severity:       conflict.SeverityWarning,
				Title:          "QUIC 443 collision",
				Description:    "Caddy is listening on UDP 443",
				Recommendation: "Disable HTTP/3 in Caddy",
				CanAutoFix:     true,
			},
		},
		RawProbe: &probe.ProbeResult{
			NodeID:    "test-node",
			Host:      "localhost",
			OS:        "linux/amd64",
			CheckedAt: time.Now(),
		},
	}

	jsonStr, err := RenderJSON(rep)
	if err != nil {
		t.Fatalf("RenderJSON failed: %v", err)
	}

	var parsed map[string]interface{}
	if err := json.Unmarshal([]byte(jsonStr), &parsed); err != nil {
		t.Fatalf("invalid JSON output: %v", err)
	}

	termStr := RenderTerminal(rep)
	if !strings.Contains(termStr, "ПРЕДПОЛЕТНАЯ ДИАГНОСТИКА УЗЛА") {
		t.Fatalf("expected terminal output to contain header")
	}
	if !strings.Contains(termStr, "QUIC 443 collision") {
		t.Fatalf("expected terminal output to contain issue title")
	}
}
