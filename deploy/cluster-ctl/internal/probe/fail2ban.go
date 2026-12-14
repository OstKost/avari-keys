package probe

import (
	"context"
	"net"
	"regexp"
	"strconv"
	"strings"
)

var actionName = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// CheckSSHBanScope reads the effective sshd actions from the running fail2ban
// daemon. Unknown actions need operator review. No firewall command is executed
// by this check other than reading UFW status.
func CheckSSHBanScope(ctx context.Context, sshPort int, run Command) DoctorCheck {
	check := DoctorCheck{"fail2ban_ssh_scope", "unverified"}
	rules, ruleErr := run(ctx, "ufw", "status")
	if ruleErr == nil && hasBroadUFWHostRule(rules) {
		check.State = "broad_ufw_rule"
	}
	output, err := run(ctx, "fail2ban-client", "get", "sshd", "actions")
	const header = "The jail sshd has the following actions:\n"
	if err != nil || !strings.HasPrefix(output, header) {
		return check
	}
	actions := strings.Split(strings.TrimPrefix(output, header), ",")
	scoped := len(actions) > 0
	for _, action := range actions {
		action = strings.TrimSpace(action)
		if !actionName.MatchString(action) {
			scoped = false
			continue
		}
		property := func(key string) string {
			value, err := run(ctx, "fail2ban-client", "get", "sshd", "action", action, key)
			if err != nil {
				return ""
			}
			return strings.TrimSpace(value)
		}
		ban := property("actionban")
		if (action == "ufw" && property("application") == "") || strings.HasSuffix(action, "-allports") {
			check.State = "all_ports"
			return check
		}

		actionType := property("type")
		if actionType == "allports" {
			check.State = "all_ports"
			return check
		}
		switch action {
		case "iptables", "iptables-multiport", "nftables", "nftables-multiport":
			port := property("port")
			if port == "ssh" {
				port = "22"
			}
			if actionType != "multiport" || property("protocol") != "tcp" ||
				port != strconv.Itoa(sshPort) || ban == "" || property("actionunban") == "" {
				scoped = false
			}
		default:
			scoped = false
		}
	}
	if scoped && check.State != "broad_ufw_rule" {
		check.State = "ok"
	}
	return check
}

// An existing UFW host-wide deny may outlive the originating jail configuration.
// UFW status does not establish provenance.
func hasBroadUFWHostRule(rules string) bool {
	for _, line := range strings.Split(rules, "\n") {
		line, _, _ = strings.Cut(line, "#")
		fields := strings.Fields(strings.ReplaceAll(line, " (v6)", ""))
		if len(fields) == 3 && fields[0] == "Anywhere" &&
			(fields[1] == "DENY" || fields[1] == "REJECT") && net.ParseIP(fields[2]) != nil {
			return true
		}
	}
	return false
}
