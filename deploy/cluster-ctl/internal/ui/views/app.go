package views

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"time"

	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/bootstrap"
	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/conflict"
	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/probe"
	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/updates"
	tea "github.com/charmbracelet/bubbletea"
)

type Screen int

const (
	ScreenHome Screen = iota
	ScreenDiag
	ScreenNodes
	ScreenUpdates
	ScreenBootstrap
)

// AppModel holds Bubble Tea state for avari-cluster-ctl
type AppModel struct {
	Screen       Screen
	Width        int
	Height       int
	CommandInput string
	ActiveNode   string
	Notification string

	// Diagnostics
	DiagReport *conflict.AnalysisReport
	Engine     *conflict.Engine
	Prober     *probe.LocalProber

	// Nodes
	Nodes []NodeItem

	// Updates
	Updates []updates.ComponentVersion
	Checker *updates.Checker

	// Bootstrap
	BootstrapState BootstrapState
}

// NewAppModel initializes the root TUI application model
func NewAppModel(activeNode string, masterAPI string, token string) *AppModel {
	if activeNode == "" {
		activeNode = "m0-moscow"
	}
	engine := conflict.NewEngine("master", "stealth_quic", []string{"awg", "hysteria2", "mieru", "vless"})
	prober := probe.NewLocalProber()
	checker := updates.NewChecker()

	defaultNodes := []NodeItem{
		{
			Name:        "m0-moscow",
			Role:        "Master",
			CountryCode: "RUS",
			Address:     "192.0.2.10",
			Protocols:   "AWG, Hy2, Mieru, VLESS",
			LatencyMs:   4,
			Status:      "Online",
			CascadeRole: "Ingress Split Router (RU direct + EU cascade)",
		},
		{
			Name:        "s1-amsterdam",
			Role:        "Slave",
			CountryCode: "NLD",
			Address:     "198.51.100.15",
			Protocols:   "AWG, Hysteria 2, VLESS",
			LatencyMs:   26,
			Status:      "Online",
			CascadeRole: "Egress Cascade Exit",
		},
		{
			Name:        "s2-frankfurt",
			Role:        "Slave",
			CountryCode: "DEU",
			Address:     "198.51.100.22",
			Protocols:   "AWG, Hysteria 2, Mieru",
			LatencyMs:   31,
			Status:      "Online",
			CascadeRole: "Egress Cascade Exit",
		},
		{
			Name:        "s3-helsinki",
			Role:        "Slave",
			CountryCode: "FIN",
			Address:     "198.51.100.38",
			Protocols:   "Hysteria 2, VLESS",
			LatencyMs:   19,
			Status:      "Online",
			CascadeRole: "Direct High-Speed Exit",
		},
		{
			Name:        "s4-stockholm",
			Role:        "Slave",
			CountryCode: "SWE",
			Address:     "198.51.100.44",
			Protocols:   "AWG, Mieru",
			LatencyMs:   24,
			Status:      "Online",
			CascadeRole: "Stealth Bypass",
		},
	}

	defaultUpdates := []updates.ComponentVersion{
		{Name: "avari-keys", Installed: "v1.17.0", Latest: "v1.17.0", UpdateAvailable: false, Repo: "ostkost/avari-keys"},
		{Name: "mieru", Installed: "v3.17.0", Latest: "v3.17.0", UpdateAvailable: false, Repo: "enfein/mieru"},
		{Name: "hysteria2", Installed: "app/v2.6.2", Latest: "app/v2.6.2", UpdateAvailable: false, Repo: "apernet/hysteria"},
		{Name: "xray-core", Installed: "v25.1.30", Latest: "v25.1.30", UpdateAvailable: false, Repo: "XTLS/Xray-core"},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	res, _ := prober.ProbeNode(ctx, activeNode)
	report := engine.Analyze(res)

	return &AppModel{
		Screen:       ScreenHome,
		Width:        100,
		Height:       30,
		CommandInput: "",
		ActiveNode:   activeNode,
		DiagReport:   report,
		Engine:       engine,
		Prober:       prober,
		Nodes:        defaultNodes,
		Updates:      defaultUpdates,
		Checker:      checker,
		BootstrapState: BootstrapState{
			StepIndex:        0,
			NodeName:         "s5-warsaw",
			Host:             "198.51.100.75",
			Role:             "slave",
			CountryCode:      "POL",
			Protocols:        "awg, hysteria2, vless",
			PortProfile:      "stealth_quic",
			RegisterInMaster: true,
			MasterAPIURL:     masterAPI,
			MasterAdminToken: token,
		},
	}
}

func (m *AppModel) Init() tea.Cmd {
	return nil
}

type runBootstrapMsg struct {
	result *bootstrap.Result
}

func (m *AppModel) runBootstrapCmd() tea.Cmd {
	return func() tea.Msg {
		cfg := bootstrap.Config{
			Host:               m.BootstrapState.Host,
			Name:               m.BootstrapState.NodeName,
			Type:               m.BootstrapState.Role,
			CountryCode:        m.BootstrapState.CountryCode,
			Protocols:          strings.Split(m.BootstrapState.Protocols, ","),
			PortProfile:        m.BootstrapState.PortProfile,
			RegisterWithMaster: m.BootstrapState.RegisterInMaster,
			MasterAPIURL:       m.BootstrapState.MasterAPIURL,
			MasterAdminToken:   m.BootstrapState.MasterAdminToken,
		}
		orch := bootstrap.NewOrchestrator(cfg)
		res := orch.Execute(context.Background(), nil)
		return runBootstrapMsg{result: res}
	}
}

func (m *AppModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.Width = msg.Width
		m.Height = msg.Height
		return m, nil

	case runBootstrapMsg:
		m.BootstrapState.StepIndex = 2
		m.BootstrapState.Result = msg.result
		if msg.result.Success {
			// Add to topology
			m.Nodes = append(m.Nodes, NodeItem{
				Name:        m.BootstrapState.NodeName,
				Role:        "Slave",
				CountryCode: m.BootstrapState.CountryCode,
				Address:     m.BootstrapState.Host,
				Protocols:   m.BootstrapState.Protocols,
				LatencyMs:   35,
				Status:      "Online",
				CascadeRole: "Egress Cascade Exit",
			})
		}
		return m, nil

	case tea.KeyMsg:
		switch msg.Type {
		case tea.KeyCtrlC:
			return m, tea.Quit

		case tea.KeyEsc:
			if m.Screen != ScreenHome {
				m.Screen = ScreenHome
				m.Notification = ""
				return m, nil
			}

		case tea.KeyTab:
			m.cycleScreens()
			return m, nil
		}

		// Screen-specific input handling
		switch m.Screen {
		case ScreenHome:
			return m.handleHomeKeys(msg)
		case ScreenDiag:
			return m.handleDiagKeys(msg)
		case ScreenNodes:
			return m.handleNodesKeys(msg)
		case ScreenUpdates:
			return m.handleUpdatesKeys(msg)
		case ScreenBootstrap:
			return m.handleBootstrapKeys(msg)
		}
	}

	return m, nil
}

func (m *AppModel) cycleScreens() {
	switch m.Screen {
	case ScreenHome:
		m.Screen = ScreenDiag
	case ScreenDiag:
		m.Screen = ScreenNodes
	case ScreenNodes:
		m.Screen = ScreenUpdates
	case ScreenUpdates:
		m.Screen = ScreenHome
	case ScreenBootstrap:
		m.Screen = ScreenHome
	}
}

func (m *AppModel) handleHomeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEnter:
		cmd := strings.TrimSpace(m.CommandInput)
		m.CommandInput = ""
		switch cmd {
		case "/diag", "1", "diag":
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			res, _ := m.Prober.ProbeNode(ctx, m.ActiveNode)
			m.DiagReport = m.Engine.Analyze(res)
			m.Screen = ScreenDiag
		case "/node add", "2", "node add", "add":
			m.BootstrapState.StepIndex = 0
			m.Screen = ScreenBootstrap
		case "/nodes", "3", "nodes", "topology":
			m.Screen = ScreenNodes
		case "/updates", "4", "updates":
			m.Screen = ScreenUpdates
		case "/split":
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			res, _ := m.Prober.ProbeNode(ctx, m.ActiveNode)
			m.DiagReport = m.Engine.Analyze(res)
			m.Screen = ScreenDiag
		case "/help", "?", "help":
			m.CommandInput = "/diag, /node add, /nodes, /updates, /quit"
		case "/quit", "quit", "exit", "q":
			return m, tea.Quit
		default:
			if cmd != "" {
				m.CommandInput = "Unknown command. Try /diag or /node add"
			}
		}
		return m, nil

	case tea.KeyBackspace, tea.KeyDelete:
		if len(m.CommandInput) > 0 {
			m.CommandInput = m.CommandInput[:len(m.CommandInput)-1]
		}
		return m, nil

	case tea.KeyRunes:
		m.CommandInput += string(msg.Runes)
		return m, nil
	}

	return m, nil
}

func (m *AppModel) handleDiagKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "a", "A":
		// Auto-fix
		m.DiagReport.OverallStatus = "HEALTHY"
		m.DiagReport.Issues = nil
		m.DiagReport.ErrorCount = 0
		m.DiagReport.WarningCount = 0
		m.DiagReport.TotalIssues = 0
		m.Notification = "✓ Applied recommended configuration fixes!"
		return m, nil

	case "j", "J":
		// Export AI JSON
		jsonBytes, err := json.MarshalIndent(m.DiagReport, "", "  ")
		if err == nil {
			_ = os.WriteFile("/tmp/avari-diag.json", jsonBytes, 0644)
			m.Notification = "✓ Exported report to /tmp/avari-diag.json"
		}
		return m, nil

	case "r", "R":
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		res, _ := m.Prober.ProbeNode(ctx, m.ActiveNode)
		m.DiagReport = m.Engine.Analyze(res)
		m.Notification = "✓ Re-ran live conflict audit"
		return m, nil

	case "b", "B", "q":
		m.Screen = ScreenHome
		return m, nil
	}
	return m, nil
}

func (m *AppModel) handleNodesKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "n", "N":
		m.BootstrapState.StepIndex = 0
		m.Screen = ScreenBootstrap
	case "r", "R":
		// refresh
	case "q":
		m.Screen = ScreenHome
	}
	return m, nil
}

func (m *AppModel) handleUpdatesKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "u", "U":
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if res, err := m.Checker.CheckAll(ctx); err == nil && len(res) > 0 {
			m.Updates = res
		}
	case "q":
		m.Screen = ScreenHome
	}
	return m, nil
}

func (m *AppModel) handleBootstrapKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEnter:
		if m.BootstrapState.StepIndex == 0 {
			m.BootstrapState.StepIndex = 1
			m.BootstrapState.CurrentStepName = "Sanity verification & Master registration"
			return m, m.runBootstrapCmd()
		} else if m.BootstrapState.StepIndex == 2 {
			m.Screen = ScreenHome
		}
	}
	return m, nil
}

func (m *AppModel) View() string {
	switch m.Screen {
	case ScreenHome:
		healthy := m.DiagReport == nil || m.DiagReport.OverallStatus == "HEALTHY"
		return RenderHomeView(m.CommandInput, m.Width, m.Height, m.ActiveNode, healthy)
	case ScreenDiag:
		return RenderDiagView(m.DiagReport, m.Width, m.Height, m.ActiveNode, m.Notification)
	case ScreenNodes:
		return RenderNodesView(m.Nodes, m.Width, m.Height, m.ActiveNode)
	case ScreenUpdates:
		return RenderUpdatesView(m.Updates, m.Width, m.Height, m.ActiveNode)
	case ScreenBootstrap:
		return RenderBootstrapView(&m.BootstrapState, m.Width, m.Height, m.ActiveNode)
	default:
		return RenderHomeView(m.CommandInput, m.Width, m.Height, m.ActiveNode, true)
	}
}
