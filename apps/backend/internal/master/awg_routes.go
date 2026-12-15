package master

import (
	"fmt"
	"net/netip"
	"sort"
	"strings"
)

func normalizeCIDRs(values []string) ([]string, error) {
	set := map[netip.Prefix]struct{}{}
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			p, err := netip.ParsePrefix(part)
			if err != nil {
				return nil, fmt.Errorf("invalid route CIDR %q", part)
			}
			set[p.Masked()] = struct{}{}
		}
	}
	items := make([]netip.Prefix, 0, len(set))
	for p := range set {
		items = append(items, p)
	}
	// Drop prefixes covered by another prefix; keep broader AllowedIPs intact.
	filtered := items[:0]
	for i, p := range items {
		covered := false
		for j, q := range items {
			if i != j && p.Addr().Is4() == q.Addr().Is4() && q.Bits() <= p.Bits() && q.Contains(p.Addr()) {
				covered = true
				break
			}
		}
		if !covered {
			filtered = append(filtered, p)
		}
	}
	items = filtered
	sort.Slice(items, func(i, j int) bool {
		if items[i].Addr().Is4() != items[j].Addr().Is4() {
			return items[i].Addr().Is4()
		}
		if c := items[i].Addr().Compare(items[j].Addr()); c != 0 {
			return c < 0
		}
		return items[i].Bits() < items[j].Bits()
	})
	out := make([]string, len(items))
	for i, p := range items {
		out[i] = p.String()
	}
	return out, nil
}

func applyClientAllowedIPs(config string, cidrs []string) string {
	if cidrs == nil {
		return config
	}
	lines := strings.Split(config, "\n")
	peer := -1
	allowed := -1
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			peer = -1
			if strings.EqualFold(t, "[Peer]") {
				peer = i
			}
		}
		if peer >= 0 && strings.Contains(t, "=") && strings.EqualFold(strings.TrimSpace(strings.SplitN(t, "=", 2)[0]), "AllowedIPs") {
			allowed = i
			break
		}
	}
	if allowed < 0 {
		return config
	}
	parts := strings.SplitN(lines[allowed], "=", 2)
	existing, _ := normalizeCIDRs([]string{parts[1]})
	combined, _ := normalizeCIDRs(append(existing, cidrs...))
	lines[allowed] = parts[0] + "= " + strings.Join(combined, ", ")
	return strings.Join(lines, "\n")
}

func applyBlockedResourceRoutes(config string, cidrs []string) string {
	lines := strings.Split(config, "\n")
	peer := -1
	allowed := -1
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			peer = -1
			if strings.EqualFold(t, "[Peer]") {
				peer = i
			}
		}
		if peer >= 0 && strings.Contains(t, "=") && strings.EqualFold(strings.TrimSpace(strings.SplitN(t, "=", 2)[0]), "AllowedIPs") {
			allowed = i
			break
		}
	}
	if allowed < 0 {
		return config
	}
	out, err := normalizeCIDRs(cidrs)
	if err != nil {
		return config
	}
	lines[allowed] = strings.SplitN(lines[allowed], "=", 2)[0] + "= " + strings.Join(out, ", ")
	return strings.Join(lines, "\n")
}
