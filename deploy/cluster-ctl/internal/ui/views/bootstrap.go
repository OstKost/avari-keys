package views

import (
	"fmt"
	"strings"

	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/bootstrap"
	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/ui/components"
	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/ui/theme"
	"github.com/charmbracelet/lipgloss"
)

// BootstrapState captures form state and execution progress
type BootstrapState struct {
	StepIndex        int // 0: Form, 1: Running, 2: Finished
	NodeName         string
	Host             string
	Role             string // "slave" or "master"
	CountryCode      string
	Protocols        string // comma-separated e.g. "awg, hysteria2, mieru"
	PortProfile      string // "stealth_quic" or "classic_awg"
	RegisterInMaster bool
	MasterAPIURL     string
	MasterAdminToken string
	CurrentStepName  string
	Result           *bootstrap.Result
}

// RenderBootstrapView renders the bootstrap form and execution progress
func RenderBootstrapView(state *BootstrapState, width, height int, activeNode string) string {
	if width <= 0 {
		width = 96
	}

	header := lipgloss.NewStyle().
		Foreground(theme.LipCyan).
		Bold(true).
		Render("Node Bootstrap & Cluster Join Wizard") +
		lipgloss.NewStyle().Foreground(theme.LipMuted).Render(" • 60-Second Setup")

	var body string

	switch state.StepIndex {
	case 0: // Configuration Summary Form
		summaryTitle := lipgloss.NewStyle().Foreground(theme.LipGold).Bold(true).Render("Bootstrap Parameters:")
		rows := []string{
			fmt.Sprintf("• Node Name:           %s", lipgloss.NewStyle().Foreground(theme.LipText).Bold(true).Render(state.NodeName)),
			fmt.Sprintf("• Host IP / Hostname:  %s", lipgloss.NewStyle().Foreground(theme.LipText).Render(state.Host)),
			fmt.Sprintf("• Role:                %s", lipgloss.NewStyle().Foreground(theme.LipCyan).Render(state.Role)),
			fmt.Sprintf("• Country Code:        %s", lipgloss.NewStyle().Foreground(theme.LipText).Render(state.CountryCode)),
			fmt.Sprintf("• Protocols:           %s", lipgloss.NewStyle().Foreground(theme.LipEmerald).Render(state.Protocols)),
			fmt.Sprintf("• Port Profile:        %s", lipgloss.NewStyle().Foreground(theme.LipText).Render(state.PortProfile)),
			fmt.Sprintf("• Master Registration: %t (%s)", state.RegisterInMaster, state.MasterAPIURL),
		}

		actions := lipgloss.JoinVertical(
			lipgloss.Left,
			lipgloss.NewStyle().Foreground(theme.LipMuted).Render("Press [Enter] to start provisioning  •  [esc] Cancel"),
		)

		boxContent := lipgloss.JoinVertical(lipgloss.Left, summaryTitle, "", strings.Join(rows, "\n"), "", actions)
		body = theme.CardBox.Width(width - 6).Render(boxContent)

	case 1: // Running
		spinner := lipgloss.NewStyle().Foreground(theme.LipGold).Bold(true).Render("⚡ Provisioning in progress...")
		curStep := lipgloss.NewStyle().Foreground(theme.LipCyan).Render("Current step: " + state.CurrentStepName)
		boxContent := lipgloss.JoinVertical(lipgloss.Left, spinner, "", curStep, "", "Running sanity verification, protocol setup, and Master registration...")
		body = theme.ActiveCardBox.Width(width - 6).Render(boxContent)

	case 2: // Finished
		var resBadge string
		if state.Result != nil && state.Result.Success {
			resBadge = theme.BadgePass.Render(" SUCCESS: NODE READY & REGISTERED ")
		} else {
			resBadge = theme.BadgeFail.Render(" FAILED TO BOOTSTRAP NODE ")
		}

		var logLines []string
		if state.Result != nil {
			for _, step := range state.Result.Steps {
				icon := "✓"
				if step.Status == "failed" {
					icon = "✗"
				}
				logLines = append(logLines, fmt.Sprintf("  %s %-36s [%s] (%v)", icon, step.Name, step.Status, step.Elapsed.Round(100)))
			}
			for _, warning := range state.Result.Warnings {
				logLines = append(logLines, fmt.Sprintf("  ! %s [%s]", warning.Stage, warning.State))
			}
			if state.Result.ErrorMessage != "" {
				logLines = append(logLines, "\nError: "+state.Result.ErrorMessage)
			}
		}

		boxContent := lipgloss.JoinVertical(
			lipgloss.Left,
			resBadge,
			"",
			strings.Join(logLines, "\n"),
			"",
			lipgloss.NewStyle().Foreground(theme.LipMuted).Render("Press [esc] or [Enter] to return to Mission Control"),
		)
		body = theme.CardBox.Width(width - 6).Render(boxContent)
	}

	statusBar := components.RenderStatusBar(
		"~/avari-keys ("+activeNode+")",
		"Bootstrap Wizard",
		"Esc to exit",
		width-4,
	)

	return lipgloss.JoinVertical(
		lipgloss.Left,
		header,
		"",
		body,
		"",
		statusBar,
	)
}
