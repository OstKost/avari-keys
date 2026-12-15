package master

import "testing"

func TestNormalizeCIDRs(t *testing.T) {
	got, err := normalizeCIDRs([]string{"10.0.0.0/8", "10.1.0.0/16", "10.1.0.0/16", "2001:db8::1/64"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "10.0.0.0/8" || got[1] != "2001:db8::/64" {
		t.Fatalf("unexpected normalized prefixes: %#v", got)
	}
	if _, err = normalizeCIDRs([]string{"youtube.com"}); err == nil {
		t.Fatal("expected hostname to be rejected")
	}
}

func TestApplyClientAllowedIPsOnlyPeer(t *testing.T) {
	config := "[Interface]\nAddress = 10.1.0.2/32\nAllowedIPs = 192.0.2.0/24\n\n[Peer]\nAllowedIPs = 0.0.0.0/0, ::/0\n"
	got := applyClientAllowedIPs(config, []string{"203.0.113.0/24"})
	want := "AllowedIPs = 0.0.0.0/0, ::/0"
	if !containsLine(got, want) {
		t.Fatalf("peer route missing from config: %s", got)
	}
	if containsLine(got, "203.0.113.0/24") {
		t.Fatalf("narrow route must be absorbed by existing full-tunnel prefix: %s", got)
	}
	if !containsLine(got, "AllowedIPs = 192.0.2.0/24") {
		t.Fatalf("interface was changed: %s", got)
	}
}

func TestApplyBlockedResourceRoutesReplacesFullTunnelOnPeerOnly(t *testing.T) {
	cfg := "[Interface]\nAddress = 10.1.0.2/32\nAllowedIPs = 192.0.2.0/24\n\n[Peer]\nAllowedIPs = 0.0.0.0/0, ::/0\n"
	got := applyBlockedResourceRoutes(cfg, []string{"203.0.113.8/24", "2001:db8::1/64"})
	if !containsLine(got, "AllowedIPs = 203.0.113.0/24, 2001:db8::/64") {
		t.Fatalf("unexpected client peer routes: %s", got)
	}
	if !containsLine(got, "AllowedIPs = 192.0.2.0/24") {
		t.Fatalf("interface section changed: %s", got)
	}
}
func containsLine(s, want string) bool {
	for _, line := range splitLines(s) {
		if line == want {
			return true
		}
	}
	return false
}
func splitLines(s string) []string {
	var out []string
	start := 0
	for i, c := range s {
		if c == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}
