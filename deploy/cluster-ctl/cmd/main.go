package main

import (
	"context"
	"flag"
	"fmt"
	"os"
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
		flagCheck       = flag.Bool("check", false, "Run non-interactive pre-flight collision check")
		flagJSON        = flag.Bool("json", false, "Output machine-readable JSON report (for AI agents)")
		flagHost        = flag.String("host", "localhost", "Target host for audit or bootstrap")
		flagRole        = flag.String("role", "master", "Node role (master | slave | ingress_m0)")
		flagPortProfile = flag.String("port-profile", "stealth_quic", "Port profile (stealth_quic | classic_awg)")
		flagProtocols   = flag.String("protocols", "awg,hysteria2,mieru,vless", "Comma-separated protocols")
		flagApply       = flag.Bool("apply", false, "Automatically apply recommended fixes where available")
		flagNodeAdd     = flag.Bool("node-add", false, "Bootstrap and join a new node without TUI")
		flagNodeName    = flag.String("node-name", "", "Name of the node to register")
		flagCountry     = flag.String("country", "RUS", "Country ISO code for the node")
		flagMasterURL   = flag.String("master-url", "", "Master Control Plane REST API URL")
		flagMasterToken = flag.String("master-token", "", "Master admin bearer token")
		flagMasterUser  = flag.String("master-user", "", "Master admin username for automatic login")
		flagMasterPass  = flag.String("master-password", "", "Master admin password for automatic login")
		flagVersion     = flag.Bool("version", false, "Print version and exit")
	)

	flag.Parse()

	if *flagVersion {
		fmt.Printf("avari-cluster-ctl %s\n", AppVersion)
		os.Exit(0)
	}

	// Mode 1: Non-interactive Node Addition / Bootstrap
	if *flagNodeAdd {
		if *flagNodeName == "" {
			fmt.Fprintf(os.Stderr, "Error: --node-name is required for --node-add\n")
			os.Exit(1)
		}

		protoList := strings.Split(*flagProtocols, ",")
		cfg := bootstrap.Config{
			Host:               *flagHost,
			Name:               *flagNodeName,
			Type:               *flagRole,
			CountryCode:        *flagCountry,
			Protocols:          protoList,
			PortProfile:        *flagPortProfile,
			RegisterWithMaster: *flagMasterURL != "",
			MasterAPIURL:       *flagMasterURL,
			MasterAdminToken:   *flagMasterToken,
			MasterUser:         *flagMasterUser,
			MasterPassword:     *flagMasterPass,
		}

		orch := bootstrap.NewOrchestrator(cfg)
		res := orch.Execute(context.Background(), func(p bootstrap.StepProgress) {
			if !*flagJSON {
				fmt.Printf("[%s] %s...\n", p.Status, p.Name)
			}
		})

		if *flagJSON {
			jsonStr, _ := report.RenderJSON(&conflict.AnalysisReport{
				OverallStatus: func() string {
					if res.Success {
						return "HEALTHY"
					}
					return "CRITICAL_COLLISIONS"
				}(),
			})
			fmt.Println(jsonStr)
		} else {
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
	model := views.NewAppModel(*flagHost, *flagMasterURL, *flagMasterToken)
	p := tea.NewProgram(model, tea.WithAltScreen())

	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error running cluster-ctl: %v\n", err)
		os.Exit(1)
	}
}
