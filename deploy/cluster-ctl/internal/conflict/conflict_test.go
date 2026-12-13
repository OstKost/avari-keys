package conflict

import (
	"testing"
	"time"

	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/probe"
)

func TestHealthyNode(t *testing.T) {
	engine := NewEngine("master", "stealth_quic", []string{"awg", "hysteria2"})
	cleanProbe := &probe.ProbeResult{
		NodeID:    "test-clean",
		CheckedAt: time.Now(),
		Ports: []probe.PortCheck{
			{Port: 443, Protocol: "udp", InUse: false},
			{Port: 443, Protocol: "tcp", InUse: false},
			{Port: 51820, Protocol: "udp", InUse: false},
		},
		Subnets: []probe.SubnetCheck{
			{RequestedCIDR: "10.8.0.0/24", HasCollision: false},
		},
	}

	report := engine.Analyze(cleanProbe)
	if report.OverallStatus != "HEALTHY" {
		t.Fatalf("expected HEALTHY status, got %s", report.OverallStatus)
	}
	if len(report.Issues) != 0 {
		t.Fatalf("expected 0 issues, got %d", len(report.Issues))
	}
}

func TestCaddyQUICClash(t *testing.T) {
	engine := NewEngine("slave", "stealth_quic", []string{"hysteria2"})
	probeData := &probe.ProbeResult{
		NodeID:    "test-caddy-clash",
		CheckedAt: time.Now(),
		Services: []probe.ServiceCheck{
			{Name: "hysteria-server", Active: true, Status: "running"},
		},
		Ports: []probe.PortCheck{
			{Port: 443, Protocol: "udp", InUse: true, ProcessName: "caddy"},
		},
	}

	report := engine.Analyze(probeData)
	if report.OverallStatus != "WARNINGS" {
		t.Fatalf("expected WARNINGS status, got %s", report.OverallStatus)
	}
	if len(report.Issues) != 1 {
		t.Fatalf("expected 1 issue, got %d", len(report.Issues))
	}
	if report.Issues[0].Code != "caddy_quic_port_clash" {
		t.Fatalf("expected code caddy_quic_port_clash, got %s", report.Issues[0].Code)
	}
	if !report.Issues[0].CanAutoFix {
		t.Fatalf("expected can_auto_fix to be true")
	}
}

func TestExpectedProtocolServicesMustBeRunning(t *testing.T) {
	engine := NewEngine("slave", "stealth_quic", []string{"awg", "hysteria2", "mieru", "vless"})
	probeData := &probe.ProbeResult{
		NodeID: "clean-node-without-protocols",
		Services: []probe.ServiceCheck{
			{Name: "awg-quick@awg0", Status: "inactive"},
			{Name: "hysteria-server", Status: "inactive"},
			{Name: "mita", Status: "not_installed"},
			{Name: "avari-vless", Status: "inactive"},
		},
	}

	report := engine.Analyze(probeData)
	if report.OverallStatus != "CRITICAL_COLLISIONS" {
		t.Fatalf("expected CRITICAL_COLLISIONS status, got %s", report.OverallStatus)
	}
	if report.ErrorCount != 4 {
		t.Fatalf("expected four protocol service errors, got %d", report.ErrorCount)
	}
}

func TestManagementTransportDown(t *testing.T) {
	engine := NewEngine("master", "stealth_quic", nil)
	probeData := &probe.ProbeResult{
		NodeID: "test-master",
		Services: []probe.ServiceCheck{
			{Name: "avari-s0-transport", Active: false, Status: "failed"},
			{Name: "avari-s1-transport", Active: true, Status: "running"},
		},
	}

	report := engine.Analyze(probeData)
	if report.WarningCount != 1 || len(report.Issues) != 1 {
		t.Fatalf("expected one management transport warning, got %d issues", len(report.Issues))
	}
	if report.Issues[0].Code != "management_transport_down" {
		t.Fatalf("expected management_transport_down, got %s", report.Issues[0].Code)
	}
}

func TestSubnetCollision(t *testing.T) {
	engine := NewEngine("master", "stealth_quic", []string{"awg"})
	probeData := &probe.ProbeResult{
		NodeID:    "test-subnet-clash",
		CheckedAt: time.Now(),
		Subnets: []probe.SubnetCheck{
			{RequestedCIDR: "10.8.0.0/24", HasCollision: true, CollidesWith: "10.8.0.5/24"},
		},
	}

	report := engine.Analyze(probeData)
	if report.OverallStatus != "CRITICAL_COLLISIONS" {
		t.Fatalf("expected CRITICAL_COLLISIONS status, got %s", report.OverallStatus)
	}
	if report.ErrorCount != 1 {
		t.Fatalf("expected 1 error, got %d", report.ErrorCount)
	}
}
