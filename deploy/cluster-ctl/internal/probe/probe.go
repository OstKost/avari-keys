package probe

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// PortCheck reports the binding state of a network port
type PortCheck struct {
	Port        int    `json:"port"`
	Protocol    string `json:"protocol"` // "tcp" | "udp"
	InUse       bool   `json:"in_use"`
	ProcessName string `json:"process_name,omitempty"`
	PID         int    `json:"pid,omitempty"`
}

// SubnetCheck reports whether a VPN subnet overlaps with existing network interfaces
type SubnetCheck struct {
	RequestedCIDR string `json:"requested_cidr"`
	CollidesWith  string `json:"collides_with,omitempty"`
	HasCollision  bool   `json:"has_collision"`
}

// ServiceCheck reports systemd daemon status
type ServiceCheck struct {
	Name   string `json:"name"`
	Active bool   `json:"active"`
	Status string `json:"status"` // "running", "failed", "inactive", "not_installed"
}

// ProbeResult contains all discovery telemetry for a node
type ProbeResult struct {
	NodeID          string         `json:"node_id"`
	Host            string         `json:"host"`
	OS              string         `json:"os"`
	CheckedAt       time.Time      `json:"checked_at"`
	Ports           []PortCheck    `json:"ports"`
	Subnets         []SubnetCheck  `json:"subnets"`
	Services        []ServiceCheck `json:"services"`
	HasCascadeSplit bool           `json:"has_cascade_split"`
	RUSubnetsCount  int            `json:"ru_subnets_count"`
}

// Prober defines the inspection interface for local or remote hosts
type Prober interface {
	ProbeNode(ctx context.Context, host string) (*ProbeResult, error)
}

// LocalProber inspects the current host system
type LocalProber struct {
	StandardPorts []int
	VPNSubnets    []string
}

// NewLocalProber creates a prober for standard Avari Keys cluster ports
func NewLocalProber() *LocalProber {
	return &LocalProber{
		StandardPorts: []int{80, 443, 8080, 8081, 8443, 28443, 51820},
		VPNSubnets:    []string{"10.8.0.0/24", "10.9.0.0/24", "172.16.17.0/24", "172.16.61.0/24"},
	}
}

// ProbeNode performs inspection of ports, subnets, and services on the host
func (p *LocalProber) ProbeNode(ctx context.Context, host string) (*ProbeResult, error) {
	result := &ProbeResult{
		NodeID:    "local-node",
		Host:      host,
		OS:        runtime.GOOS + "/" + runtime.GOARCH,
		CheckedAt: time.Now().UTC(),
		Ports:     make([]PortCheck, 0),
		Subnets:   make([]SubnetCheck, 0),
		Services:  make([]ServiceCheck, 0),
	}

	// 1. Probe TCP and UDP Ports
	for _, port := range p.StandardPorts {
		// Test TCP
		tcpCheck := PortCheck{Port: port, Protocol: "tcp"}
		if isTCPPortBound(port) {
			tcpCheck.InUse = true
			tcpCheck.ProcessName = findProcessForPort("tcp", port)
		}
		result.Ports = append(result.Ports, tcpCheck)

		// Test UDP
		udpCheck := PortCheck{Port: port, Protocol: "udp"}
		if isUDPPortBound(port) {
			udpCheck.InUse = true
			udpCheck.ProcessName = findProcessForPort("udp", port)
		}
		result.Ports = append(result.Ports, udpCheck)
	}

	// 2. Check Subnet Overlaps with Host Interfaces
	hostSubnets := getHostSubnets()
	for _, vpnCIDR := range p.VPNSubnets {
		sc := SubnetCheck{RequestedCIDR: vpnCIDR}
		for _, hostSub := range hostSubnets {
			if cidrsOverlap(vpnCIDR, hostSub) {
				sc.HasCollision = true
				sc.CollidesWith = hostSub
				break
			}
		}
		result.Subnets = append(result.Subnets, sc)
	}

	// 3. Inspect System Services
	standardServices := []string{
		"avari-master",
		"avari-slave",
		"avari-s0-transport",
		"avari-s1-transport",
		"awg-quick@awg0",
		"hysteria-server",
		"mita",
		"avari-vless",
		"caddy",
		"systemd-resolved",
	}

	for _, sName := range standardServices {
		sc := checkSystemdService(ctx, sName)
		result.Services = append(result.Services, sc)
	}

	// 4. Cascade Split inspection
	result.HasCascadeSplit, result.RUSubnetsCount = checkCascadeSplitStatus(ctx)

	return result, nil
}

// Socket check helpers
func isTCPPortBound(port int) bool {
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return true // port is occupied
	}
	_ = ln.Close()
	return false
}

func isUDPPortBound(port int) bool {
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	conn, err := net.ListenPacket("udp", addr)
	if err != nil {
		return true // port is occupied
	}
	_ = conn.Close()
	return false
}

// findProcessForPort tries to extract process name via lsof or ss
func findProcessForPort(proto string, port int) string {
	// Try lsof first (available on macOS and Linux)
	if path, err := exec.LookPath("lsof"); err == nil {
		out, err := exec.Command(path, "-nP", fmt.Sprintf("-i%s:%d", proto, port)).Output()
		if err == nil && len(out) > 0 {
			lines := strings.Split(string(out), "\n")
			if len(lines) > 1 {
				fields := strings.Fields(lines[1])
				if len(fields) > 0 {
					return fields[0]
				}
			}
		}
	}

	// Try ss on Linux
	if path, err := exec.LookPath("ss"); err == nil {
		flag := "-tlpn"
		if proto == "udp" {
			flag = "-ulpn"
		}
		out, err := exec.Command(path, flag, fmt.Sprintf("sport = :%d", port)).Output()
		if err == nil && len(out) > 0 {
			outStr := string(out)
			if strings.Contains(outStr, "caddy") {
				return "caddy"
			}
			if strings.Contains(outStr, "hysteria") {
				return "hysteria"
			}
			if strings.Contains(outStr, "nginx") {
				return "nginx"
			}
			if strings.Contains(outStr, "xray") {
				return "xray"
			}
			if strings.Contains(outStr, "mieru") {
				return "mieru"
			}
		}
	}

	return "unknown"
}

// getHostSubnets collects IP subnets from network interfaces
func getHostSubnets() []string {
	var subnets []string
	ifaces, err := net.Interfaces()
	if err != nil {
		return subnets
	}

	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			if ipNet, ok := addr.(*net.IPNet); ok {
				if ipNet.IP.To4() != nil {
					subnets = append(subnets, ipNet.String())
				}
			}
		}
	}
	return subnets
}

// cidrsOverlap checks whether two IPv4 subnets intersect
func cidrsOverlap(c1, c2 string) bool {
	_, net1, err1 := net.ParseCIDR(c1)
	_, net2, err2 := net.ParseCIDR(c2)
	if err1 != nil || err2 != nil {
		return false
	}
	return net1.Contains(net2.IP) || net2.Contains(net1.IP)
}

// checkSystemdService inspects a unit state via systemctl
func checkSystemdService(ctx context.Context, name string) ServiceCheck {
	sc := ServiceCheck{Name: name, Status: "not_installed"}

	path, err := exec.LookPath("systemctl")
	if err != nil {
		return sc // systemctl not present (e.g. Darwin / docker test without systemd)
	}

	out, err := exec.CommandContext(ctx, path, "is-active", name).Output()
	state := strings.TrimSpace(string(out))
	if err == nil && state == "active" {
		sc.Active = true
		sc.Status = "running"
	} else if state == "failed" {
		sc.Status = "failed"
	} else if state == "inactive" {
		sc.Status = "inactive"
	}

	return sc
}

// checkCascadeSplitStatus probes ipset ru_subnets and policy table
func checkCascadeSplitStatus(ctx context.Context) (bool, int) {
	ipsetPath, err := exec.LookPath("ipset")
	if err != nil {
		return false, 0
	}

	out, err := exec.CommandContext(ctx, ipsetPath, "list", "ru_subnets").Output()
	if err != nil {
		return false, 0
	}

	outStr := string(out)
	count := 0
	for _, line := range strings.Split(outStr, "\n") {
		if strings.HasPrefix(line, "Number of entries:") {
			fields := strings.Fields(line)
			if len(fields) >= 4 {
				count, _ = strconv.Atoi(fields[3])
			}
		}
	}

	return count > 0, count
}
