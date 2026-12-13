package bootstrap

import (
	"context"
	_ "embed"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/probe"
)

//go:embed assets/configure-ssh-fail2ban.sh
var configureSSHFail2banScript string

func configureSSHFail2ban(ctx context.Context, e Executor) (probe.DoctorCheck, error) {
	// A transient system service finishes its transaction even if the SSH
	// channel disappears. Only the script's fixed result codes are returned.
	payload := base64.StdEncoding.EncodeToString([]byte(configureSSHFail2banScript))
	command := "if command -v apt-get >/dev/null && command -v systemd-run >/dev/null && [ -d /run/systemd/system ]; then " +
		"systemd-run --quiet --wait --pipe --collect --description='Avari SSH jail bootstrap' -p RuntimeMaxSec=240 -p TimeoutStopSec=90 /bin/bash -c 'base64 -d <<< \"$1\" | /bin/bash' avari-ssh-fail2ban " +
		payload + "; else printf 'AVARI_FAIL2BAN unsupported_platform\\n'; fi"
	out, err := e.Run(ctx, command)
	check := probe.DoctorCheck{Stage: "fail2ban_ssh_bootstrap", State: "unverified"}
	for _, line := range strings.Split(out, "\n") {
		state, ok := strings.CutPrefix(line, "AVARI_FAIL2BAN ")
		if !ok {
			continue
		}
		switch state {
		case "installed", "already_configured", "existing_configuration", "managed_jail_unverified",
			"ssh_port_unverified", "firewall_backend_unavailable", "package_unavailable", "unsupported_platform", "busy",
			"rolled_back_mask", "rolled_back_package", "rolled_back_configuration", "rolled_back_start", "rolled_back_enable",
			"rollback_failed_mask", "rollback_failed_package", "rollback_failed_configuration", "rollback_failed_start", "rollback_failed_enable":
			check.State = state
		}
	}
	if err != nil || check.State == "unverified" {
		return check, fmt.Errorf("SSH-only fail2ban setup: %s", check.State)
	}
	return check, nil
}
