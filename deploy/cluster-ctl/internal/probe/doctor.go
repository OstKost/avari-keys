package probe

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type DoctorOptions struct {
	CheckVless     bool
	SSHPort        int
	VlessPort      int
	SlavePort      int
	ExpectedSNI    string
	ExpectedTarget string
}

type DoctorCheck struct {
	Stage string `json:"stage"`
	State string `json:"state"`
}

type Command func(context.Context, string, ...string) (string, error)

func localCommand(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// Doctor inspects the node it runs on. Reports contain only predefined stage names
// and states. Command output, response data and endpoint addresses stay local.
func Doctor(ctx context.Context, opts DoctorOptions) []DoctorCheck {
	client := &http.Client{
		Timeout:       4 * time.Second,
		Transport:     &http.Transport{},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer client.CloseIdleConnections()
	get := func(path, token string, dst any) (int, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		if err != nil {
			return 0, err
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return resp.StatusCode, fmt.Errorf("unexpected HTTP status")
		}
		return resp.StatusCode, json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(dst)
	}

	checks := []DoctorCheck{CheckSSHBanScope(ctx, opts.SSHPort, localCommand)}
	if !opts.CheckVless {
		return checks
	}
	return append(checks, checkVless(ctx, opts, localCommand, os.ReadFile, get)...)
}

type doctorGET func(string, string, any) (int, error)

const gateDoctorURL = "http://127.0.0.1:9081/v1"
const xrayConfigPath = "/etc/xray/config.json"

var (
	gateVersion = regexp.MustCompile(`^avari-server-gate version v?([0-9]+)\.([0-9]+)\.([0-9]+)(?:\s|$)`)
	xrayVersion = regexp.MustCompile(`^Xray ([0-9]+)\.([0-9]+)\.([0-9]+)(?:\s|$)`)
	processID   = regexp.MustCompile(`^[1-9][0-9]*$`)
)

func versionTuple(pattern *regexp.Regexp, output string) [3]int {
	var version [3]int
	if parts := pattern.FindStringSubmatch(output); parts != nil {
		for i := range version {
			value, err := strconv.Atoi(parts[i+1])
			if err != nil {
				return [3]int{}
			}
			version[i] = value
		}
	}
	return version
}

// Read the version from the actual running executable, including an older
// executable still in use after replacement. Only run the packaged binaries.
func runningVersion(ctx context.Context, run Command, pid, path string) string {
	executable := "/proc/" + pid + "/exe"
	target, err := run(ctx, "readlink", executable)
	if err != nil || strings.TrimSuffix(target, " (deleted)") != path {
		return ""
	}
	output, err := run(ctx, executable, "version")
	if err != nil {
		return ""
	}
	return output
}

func checkVless(ctx context.Context, opts DoctorOptions, run Command, readFile func(string) ([]byte, error), get doctorGET) []DoctorCheck {
	var checks []DoctorCheck
	record := func(stage string, ok bool) {
		state := "ok"
		if !ok {
			state = "failed"
		}
		checks = append(checks, DoctorCheck{stage, state})
	}

	tokenBytes, err := readFile("/etc/avari-server-gate/token")
	token := strings.TrimSpace(string(tokenBytes))
	record("gate_token", err == nil && token != "")
	port := opts.VlessPort
	if err == nil && token != "" {
		var capabilities struct {
			VlessClients int `json:"vless_clients"`
		}
		code, err := get(gateDoctorURL+"/capabilities", token, &capabilities)
		switch code {
		case http.StatusUnauthorized, http.StatusForbidden:
			checks[len(checks)-1].State = "failed"
		case 0:
			record("gate_unavailable", false)
		default:
			record("gate_capabilities", err == nil && capabilities.VlessClients == 1)
		}

		var clients struct {
			Clients []string `json:"clients"`
		}
		if err == nil && capabilities.VlessClients == 1 {
			_, err := get(gateDoctorURL+"/vless/clients", token, &clients)
			record("gate_clients", err == nil && clients.Clients != nil)
		}

		var status struct {
			Installed  bool `json:"installed"`
			Active     bool `json:"systemd_active"`
			Configured bool `json:"configured"`
			Port       int  `json:"port"`
		}
		if _, err := get(gateDoctorURL+"/vless/status", token, &status); err == nil {
			if port == 0 {
				port = status.Port
			}
			record("config", status.Installed && status.Active && status.Configured && status.Port == port && port > 0 && port <= 65535)
		} else {
			record("config", false)
		}
	}

	// Run the executable backing the live Gate process, which may differ from
	// the version installed on disk after an update.
	gatePID, err := run(ctx, "systemctl", "show", "avari-server-gate.service", "-p", "MainPID", "--value")
	gateOK := false
	if err == nil && processID.MatchString(gatePID) {
		output := runningVersion(ctx, run, gatePID, "/usr/local/bin/avari-server-gate")
		ver := versionTuple(gateVersion, output)
		gateOK = ver[0] > 1 || ver[0] == 1 && ver[1] >= 1
	}
	record("gate_version", gateOK)

	pid, pidErr := run(ctx, "systemctl", "show", "xray.service", "-p", "MainPID", "--value")
	execStart, unitErr := run(ctx, "systemctl", "show", "xray.service", "-p", "ExecStart", "--value")
	liveConfig := false
	versionOK := false
	if pidErr == nil && processID.MatchString(pid) {
		output := runningVersion(ctx, run, pid, "/usr/local/bin/xray")
		versionOK = compatibleXray(output)
		cmdline, err := readFile("/proc/" + pid + "/cmdline")
		liveConfig = err == nil && usesGateConfig(strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00"))
	}
	record("xray_exec_start", unitErr == nil && usesGateUnitConfig(execStart) && liveConfig)
	record("xray_version", versionOK)

	if 0 < port && port <= 65535 {
		portText := strconv.Itoa(port)
		sockets, err := run(ctx, "ss", "-Hlnpt", "sport", "=", ":"+portText)
		record("listener", err == nil && processID.MatchString(pid) && hasExternalXrayListener(sockets, pid))

		rules, err := run(ctx, "ufw", "status")
		switch {
		case err == nil && strings.HasPrefix(rules, "Status: inactive"):
			checks = append(checks, DoctorCheck{"ufw_vless", "inactive"})
		default:
			record("ufw_vless", err == nil && ufwAllowsVless(rules, portText))
		}
	}
	data, err := readFile(xrayConfigPath)
	record("reality_target", err == nil && realityMatches(data, port, opts.ExpectedSNI, opts.ExpectedTarget))

	var health struct {
		Status    string `json:"status"`
		Available bool   `json:"vless_available"`
	}
	_, err = get(fmt.Sprintf("http://127.0.0.1:%d/health", opts.SlavePort), "", &health)
	record("slave_health", err == nil && health.Status == "ok" && health.Available)
	return checks
}

// The locally verified compatibility window in TASK-116 begins with 26.6.27
// and ends before 26.9.8. The window is a policy check, independent of handshake.
func compatibleXray(output string) bool {
	v := versionTuple(xrayVersion, output)
	return v[0] == 26 && (v[1] > 6 || v[1] == 6 && v[2] >= 27) &&
		(v[1] < 9 || v[1] == 9 && v[2] < 8)
}

func usesGateUnitConfig(value string) bool {
	_, args, found := strings.Cut(value, "argv[]=")
	args, _, ended := strings.Cut(args, " ; ")
	return found && ended && usesGateConfig(strings.Fields(args))
}

func usesGateConfig(args []string) bool {
	configs := 0
	for i, arg := range args {
		flag, value, inline := strings.Cut(arg, "=")
		switch flag {
		case "-confdir", "--confdir":
			return false
		case "-c", "-config", "--config":
			if !inline && i+1 < len(args) {
				value = args[i+1]
			}
			if value != xrayConfigPath {
				return false
			}
			configs++
		}
	}
	return len(args) > 0 && configs == 1
}

func hasExternalXrayListener(sockets, pid string) bool {
	for _, line := range strings.Split(sockets, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 || !strings.Contains(line, "\"xray\",pid="+pid+",") {
			continue
		}
		host, _, err := net.SplitHostPort(fields[3])
		ip := net.ParseIP(host)
		if err == nil && (host == "*" || ip != nil && !ip.IsLoopback()) {
			return true
		}
	}
	return false
}

func ufwAllowsVless(rules, port string) bool {
	if !strings.HasPrefix(rules, "Status: active\n") {
		return false
	}
	for _, line := range strings.Split(rules, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[0] == port+"/tcp" && fields[1] == "ALLOW" && fields[2] == "Anywhere" {
			return true
		}
	}
	return false
}

func realityMatches(data []byte, port int, expectedSNI, expectedTarget string) bool {
	var config struct {
		Inbounds []struct {
			Port     int    `json:"port"`
			Protocol string `json:"protocol"`
			Stream   struct {
				Security string `json:"security"`
				Reality  struct {
					Dest        string   `json:"dest"`
					Target      string   `json:"target"`
					ServerNames []string `json:"serverNames"`
				} `json:"realitySettings"`
			} `json:"streamSettings"`
		} `json:"inbounds"`
	}
	if port <= 0 || json.Unmarshal(data, &config) != nil {
		return false
	}
	for _, in := range config.Inbounds {
		if in.Port != port || in.Protocol != "vless" || in.Stream.Security != "reality" {
			continue
		}
		reality := in.Stream.Reality
		target := reality.Target
		if target == "" {
			target = reality.Dest
		}
		host, targetPort, err := net.SplitHostPort(target)
		if err != nil || host == "" || targetPort != "443" || expectedTarget != "" && !strings.EqualFold(target, expectedTarget) {
			return false
		}
		if expectedSNI == "" {
			expectedSNI = host
		}
		for _, sni := range reality.ServerNames {
			if strings.EqualFold(expectedSNI, sni) {
				return true
			}
		}
	}
	return false
}

// ProbeVlessTCP connects to one explicitly selected service from a separate
// probe host. It checks TCP reachability only and never handles VPN credentials.
func ProbeVlessTCP(ctx context.Context, host string, port int) DoctorCheck {
	check := DoctorCheck{"external_vless_tcp", "failed"}
	if host == "" || port <= 0 || port > 65535 {
		return check
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return check
	}
	local, err := net.InterfaceAddrs()
	if err != nil {
		return check
	}
	for _, addr := range addrs {
		if addr.IP.IsLoopback() || addr.IP.IsUnspecified() || addr.IP.IsLinkLocalUnicast() {
			continue
		}
		isLocal := false
		for _, own := range local {
			if network, ok := own.(*net.IPNet); ok && network.IP.Equal(addr.IP) {
				isLocal = true
				break
			}
		}
		if isLocal {
			continue
		}
		conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(addr.String(), strconv.Itoa(port)))
		if err == nil {
			_ = conn.Close()
			check.State = "ok"
			break
		}
	}
	return check
}
