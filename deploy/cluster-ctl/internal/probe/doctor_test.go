package probe

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestDoctorDistinguishesRunningUnitDriftFromGateStatus(t *testing.T) {
	for _, tt := range []struct {
		name, unitConfig, liveConfig, xray, ufw, wantStage string
	}{
		{"ready", xrayConfigPath, xrayConfigPath, "26.6.27", "8443/tcp ALLOW Anywhere", ""},
		{"installer drop-in", "/usr/local/etc/xray/config.json", "/usr/local/etc/xray/config.json", "26.6.27", "8443/tcp ALLOW Anywhere", "xray_exec_start"},
		{"reloaded unit without restart", xrayConfigPath, "/usr/local/etc/xray/config.json", "26.6.27", "8443/tcp ALLOW Anywhere", "xray_exec_start"},
		{"incompatible version", xrayConfigPath, xrayConfigPath, "26.9.8", "8443/tcp ALLOW Anywhere", "xray_version"},
		{"missing UFW rule", xrayConfigPath, xrayConfigPath, "26.9.7", "8443/udp ALLOW Anywhere", "ufw_vless"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			run := func(_ context.Context, name string, args ...string) (string, error) {
				switch name + " " + strings.Join(args, " ") {
				case "systemctl show avari-server-gate.service -p MainPID --value":
					return "13", nil
				case "readlink /proc/13/exe":
					return "/usr/local/bin/avari-server-gate", nil
				case "/proc/13/exe version":
					return "avari-server-gate version 1.1.0 (build)", nil
				case "systemctl show xray.service -p MainPID --value":
					return "42", nil
				case "readlink /proc/42/exe":
					return "/usr/local/bin/xray (deleted)", nil
				case "/proc/42/exe version":
					return "Xray " + tt.xray + " (Xray, Penetrates Everything.)", nil
				case "systemctl show xray.service -p ExecStart --value":
					return "{ path=/usr/local/bin/xray ; argv[]=/usr/local/bin/xray run -config " + tt.unitConfig + " ; ignore_errors=no ; }", nil
				case "ss -Hlnpt sport = :8443":
					return `LISTEN 0 4096 *:8443 *:* users:(("xray",pid=42,fd=5))`, nil
				case "ufw status":
					return "Status: active\n" + tt.ufw, nil
				default:
					return "", errors.New("unexpected command")
				}
			}
			read := func(path string) ([]byte, error) {
				switch path {
				case "/etc/avari-server-gate/token":
					return []byte("fixture-token"), nil
				case "/proc/42/cmdline":
					return []byte("xray\x00run\x00-config\x00" + tt.liveConfig + "\x00"), nil
				case xrayConfigPath:
					return []byte(`{"inbounds":[{"port":8443,"protocol":"vless","streamSettings":{"security":"reality","realitySettings":{"target":"example.test:443","serverNames":["example.test"],"privateKey":"fixture-private-key"}}}]}`), nil
				default:
					return nil, errors.New("unexpected file")
				}
			}
			get := func(url, token string, dst any) (int, error) {
				if strings.HasPrefix(url, gateDoctorURL) && token != "fixture-token" {
					t.Fatal("Gate request missing its token")
				}
				var body string
				switch url {
				case gateDoctorURL + "/capabilities":
					body = `{"vless_clients":1}`
				case gateDoctorURL + "/vless/clients":
					body = `{"clients":["fixture-client"]}`
				case gateDoctorURL + "/vless/status":
					body = `{"installed":true,"configured":true,"systemd_active":true,"port":8443}`
				case "http://127.0.0.1:8081/health":
					body = `{"status":"ok","vless_available":true}`
				default:
					return 404, errors.New("unexpected path")
				}
				return 200, json.Unmarshal([]byte(body), dst)
			}
			checks := checkVless(t.Context(), DoctorOptions{SlavePort: 8081, ExpectedSNI: "example.test", ExpectedTarget: "example.test:443"}, run, read, get)
			var failed []string
			for _, check := range checks {
				if check.State != "ok" {
					failed = append(failed, check.Stage)
				}
			}
			if strings.Join(failed, ",") != tt.wantStage {
				t.Fatalf("unexpected stage results: %+v", checks)
			}
			output, err := json.Marshal(checks)
			if err != nil || strings.Contains(string(output), "fixture-") || strings.Contains(string(output), "example.test") {
				t.Fatal("unsafe diagnostic output")
			}
		})
	}
}

func TestSSHBanScopeUsesLiveActionConfiguration(t *testing.T) {
	for _, tt := range []struct {
		name, action, kind, port, ufw, want string
	}{
		{"stock action", "iptables-multiport", "multiport", "2222", "", "ok"},
		{"nftables action", "nftables", "multiport", "2222", "", "ok"},
		{"wrong port", "iptables-multiport", "multiport", "ssh", "", "unverified"},
		{"extra port", "iptables-multiport", "multiport", "2222,8443", "", "unverified"},
		{"all ports override", "nftables", "allports", "2222", "", "all_ports"},
		{"ufw action", "ufw", "", "", "", "all_ports"},
		{"leftover UFW rule", "iptables-multiport", "multiport", "2222", "Anywhere (v6) REJECT 2001:db8::1 # by Fail2Ban", "broad_ufw_rule"},
		{"scoped UFW rule", "iptables-multiport", "multiport", "2222", "2222/tcp REJECT 192.0.2.1", "ok"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			run := func(_ context.Context, name string, args ...string) (string, error) {
				switch {
				case name == "ufw":
					return tt.ufw, nil
				case strings.Join(args, " ") == "get sshd actions":
					return "The jail sshd has the following actions:\n" + tt.action, nil
				case len(args) == 5 && args[3] == tt.action:
					return map[string]string{
						"type": tt.kind, "port": tt.port, "protocol": "tcp",
						"actionban": "ban-action", "actionunban": "unban-action",
					}[args[4]], nil
				default:
					return "", errors.New("unexpected command")
				}
			}
			if check := CheckSSHBanScope(t.Context(), 2222, run); check.State != tt.want {
				t.Fatalf("got %+v, want state %s", check, tt.want)
			}
		})
	}
}
