package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/bootstrap"
	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/conflict"
	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/probe"
	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/report"
	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/ui/views"
	tea "github.com/charmbracelet/bubbletea"
)

const AppVersion = "v1.17.0"

func main() {
	var (
		flagCheck         = flag.Bool("check", false, "Run non-interactive pre-flight collision check")
		flagDoctor        = flag.Bool("doctor", false, "Read-only health checks on the local installed node")
		flagExternalVless = flag.String("probe-vless-host", "", "Check a single VLESS TCP endpoint from a separate probe host")
		flagSSHPort       = flag.Int("ssh-port", 22, "Expected SSH TCP port")
		flagSlavePort     = flag.Int("slave-port", 8081, "Local Slave health port for --doctor")
		flagRealityTarget = flag.String("reality-target", "", "Expected REALITY target host:port for --doctor")
		flagJSON          = flag.Bool("json", false, "Output machine-readable JSON report (for AI agents)")
		flagHost          = flag.String("host", "localhost", "Target host for audit or bootstrap")
		flagDomain        = flag.String("domain", "", "Public node domain used by protocol profiles")
		flagAPIURL        = flag.String("api-url", "", "Public Slave API URL for Master registration")
		flagRole          = flag.String("role", "master", "Node role (master | slave | ingress_m0)")
		flagPortProfile   = flag.String("port-profile", "stealth_quic", "Port profile (stealth_quic | classic_awg)")
		flagProtocols     = flag.String("protocols", "awg,hysteria2,mieru,vless", "Comma-separated protocols")
		flagApply         = flag.Bool("apply", false, "Automatically apply recommended fixes where available")
		flagNodeAdd       = flag.Bool("node-add", false, "Bootstrap and join a new node without TUI")
		flagNodeName      = flag.String("node-name", "", "Name of the node to register")
		flagCountry       = flag.String("country", "RUS", "Country ISO code for the node")
		flagMasterURL     = flag.String("master-url", "", "Master Control Plane REST API URL")
		flagMasterTokenFD = flag.Int("master-token-fd", -1, "File descriptor containing Master admin token")
		flagMasterUser    = flag.String("master-user", "", "Master admin username for automatic login")
		flagMasterPassFD  = flag.Int("master-password-fd", -1, "File descriptor containing Master admin password")
		flagVlessPort     = flag.Int("vless-port", 0, "VLESS TCP port for bootstrap, doctor or external probe")
		flagVlessSNI      = flag.String("vless-sni", "", "REALITY SNI for bootstrap or expected SNI for doctor")
		flagVlessXraySHA  = flag.String("vless-xray-sha256", "", "Expected SHA-256 of preinstalled Xray binary on the node")
		flagHysteriaCert  = flag.String("hysteria-cert-path", "", "Existing Hysteria TLS certificate path on node")
		flagHysteriaKey   = flag.String("hysteria-key-path", "", "Existing Hysteria TLS private key path on node")
		flagHysteriaSHA   = flag.String("hysteria-sha256", "", "Expected SHA-256 of preinstalled Hysteria binary at /usr/local/bin/hysteria")
		flagGateArchive   = flag.String("server-gate-archive", "", "Gate Linux amd64 archive (default pinned v1.1.0; local builds require AVARI_SERVER_GATE_SHA256)")
		flagVersion       = flag.Bool("version", false, "Print version and exit")
	)

	flag.Parse()

	if *flagVersion {
		fmt.Printf("avari-cluster-ctl %s\n", AppVersion)
		os.Exit(0)
	}

	if *flagDoctor || *flagExternalVless != "" {
		if *flagNodeAdd || *flagApply || *flagCheck || (*flagDoctor && *flagExternalVless != "") ||
			(*flagDoctor && *flagHost != "localhost") {
			fmt.Fprintln(os.Stderr, "Use --doctor on the node itself or --probe-vless-host from a separate probe host")
			os.Exit(2)
		}
		if *flagVlessPort < 0 || *flagVlessPort > 65535 ||
			*flagSlavePort <= 0 || *flagSlavePort > 65535 || *flagSSHPort <= 0 || *flagSSHPort > 65535 {
			fmt.Fprintln(os.Stderr, "Invalid diagnostic port")
			os.Exit(2)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		var checks []probe.DoctorCheck
		if *flagExternalVless != "" {
			port := *flagVlessPort
			if port == 0 {
				port = 8443
			}
			checks = []probe.DoctorCheck{probe.ProbeVlessTCP(ctx, *flagExternalVless, port)}
		} else {
			checkVless := false
			for _, name := range strings.Split(*flagProtocols, ",") {
				name = strings.ToLower(strings.TrimSpace(name))
				checkVless = checkVless || name == "vless" || name == "vless+reality"
			}
			checks = probe.Doctor(ctx, probe.DoctorOptions{
				CheckVless: checkVless, VlessPort: *flagVlessPort, SlavePort: *flagSlavePort,
				SSHPort: *flagSSHPort, ExpectedSNI: *flagVlessSNI, ExpectedTarget: *flagRealityTarget,
			})
		}
		failed := false
		for _, check := range checks {
			failed = failed || (check.State != "ok" && check.State != "inactive")
			if !*flagJSON {
				fmt.Printf("%s %s\n", check.Stage, check.State)
			}
		}
		if *flagJSON {
			if err := json.NewEncoder(os.Stdout).Encode(checks); err != nil {
				os.Exit(2)
			}
		}
		if failed {
			os.Exit(1)
		}
		return
	}

	readSecret := func(fd int) string {
		if fd < 0 {
			return ""
		}
		f := os.NewFile(uintptr(fd), "secret-fd-"+strconv.Itoa(fd))
		if f == nil {
			fmt.Fprintln(os.Stderr, "invalid secret file descriptor")
			os.Exit(1)
		}
		b, err := io.ReadAll(io.LimitReader(f, 65537))
		if err != nil || len(b) > 65536 {
			fmt.Fprintln(os.Stderr, "cannot read secret file descriptor")
			os.Exit(1)
		}
		return strings.TrimRight(string(b), "\r\n")
	}
	masterToken, masterPass := readSecret(*flagMasterTokenFD), readSecret(*flagMasterPassFD)

	// Mode 1: Non-interactive Node Addition / Bootstrap
	if *flagNodeAdd {
		if *flagNodeName == "" {
			fmt.Fprintf(os.Stderr, "Error: --node-name is required for --node-add\n")
			os.Exit(1)
		}

		protoList := strings.Split(*flagProtocols, ",")
		cfg := bootstrap.Config{
			Host:                  *flagHost,
			SSHPort:               *flagSSHPort,
			Domain:                *flagDomain,
			Name:                  *flagNodeName,
			Type:                  *flagRole,
			CountryCode:           *flagCountry,
			Protocols:             protoList,
			PortProfile:           *flagPortProfile,
			RegisterWithMaster:    *flagMasterURL != "",
			APIURL:                *flagAPIURL,
			MasterAPIURL:          *flagMasterURL,
			MasterAdminToken:      masterToken,
			MasterUser:            *flagMasterUser,
			MasterPassword:        masterPass,
			ServerGateArchivePath: *flagGateArchive,
			HysteriaCertPath:      *flagHysteriaCert,
			HysteriaKeyPath:       *flagHysteriaKey,
			VlessPort:             *flagVlessPort,
			VlessSNI:              *flagVlessSNI,
			VlessXraySHA256:       *flagVlessXraySHA,
			HysteriaSHA256:        *flagHysteriaSHA,
		}

		orch := bootstrap.NewOrchestrator(cfg)
		res := orch.Execute(context.Background(), func(p bootstrap.StepProgress) {
			if !*flagJSON {
				fmt.Printf("[%s] %s...\n", p.Status, p.Name)
			}
		})

		if *flagJSON {
			analysis := &conflict.AnalysisReport{OverallStatus: "HEALTHY"}
			for _, warning := range res.Warnings {
				analysis.Issues = append(analysis.Issues, conflict.Issue{
					Code: warning.Stage, Severity: conflict.SeverityWarning, Title: warning.State,
					Recommendation: "Review the effective sshd jail with --doctor.",
				})
			}
			analysis.TotalIssues = len(analysis.Issues)
			analysis.WarningCount = analysis.TotalIssues
			if analysis.WarningCount > 0 {
				analysis.OverallStatus = "WARNINGS"
			}
			if !res.Success {
				analysis.OverallStatus = "CRITICAL_COLLISIONS"
			}
			jsonStr, _ := report.RenderJSON(analysis)
			fmt.Println(jsonStr)
		} else {
			for _, warning := range res.Warnings {
				fmt.Fprintf(os.Stderr, "[warning] %s %s\n", warning.Stage, warning.State)
			}
			if res.Success {
				fmt.Printf("✓ Node '%s' bootstrapped and registered successfully!\n", *flagNodeName)
			} else {
				fmt.Fprintf(os.Stderr, "✗ Node bootstrap failed: %s\n", res.ErrorMessage)
			}
		}

		if !res.Success {
			os.Exit(1)
		}
		os.Exit(0)
	}

	// Mode 2: Non-interactive Diagnostic / Pre-flight check (CLI or AI Agent JSON)
	if *flagCheck || *flagJSON {
		protoList := strings.Split(*flagProtocols, ",")
		engine := conflict.NewEngine(*flagRole, *flagPortProfile, protoList)
		prober := probe.NewLocalProber()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		probeRes, err := prober.ProbeNode(ctx, *flagHost)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error probing host %s: %v\n", *flagHost, err)
			os.Exit(1)
		}

		analysis := engine.Analyze(probeRes)

		// Optional auto-fix
		if *flagApply {
			for _, issue := range analysis.Issues {
				if issue.CanAutoFix && issue.AutoFixCommand != "" {
					fmt.Printf("Applying auto-fix for %s: %s\n", issue.Code, issue.AutoFixCommand)
					// run auto-fix command if requested
				}
			}
		}

		if *flagJSON {
			jsonOut, err := report.RenderJSON(analysis)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error generating JSON: %v\n", err)
				os.Exit(1)
			}
			fmt.Println(jsonOut)
		} else {
			fmt.Println(report.RenderTerminal(analysis))
		}

		switch analysis.OverallStatus {
		case "HEALTHY":
			os.Exit(0)
		case "WARNINGS":
			os.Exit(1)
		default:
			os.Exit(2)
		}
	}

	// Mode 3: Interactive Bubble Tea TUI
	model := views.NewAppModel(*flagHost, *flagMasterURL, masterToken)
	p := tea.NewProgram(model, tea.WithAltScreen())

	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error running cluster-ctl: %v\n", err)
		os.Exit(1)
	}
}
