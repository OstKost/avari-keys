package views

import (
	"strings"

	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/ui/ascii"
	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/ui/components"
	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/ui/theme"
	"github.com/charmbracelet/lipgloss"
)

// RenderHomeView renders the primary Mission Control screen in Gemini CLI aesthetic
func RenderHomeView(commandInput string, width, height int, activeNode string, healthy bool) string {
	if width <= 0 {
		width = 90
	}

	headerTag := lipgloss.NewStyle().
		Foreground(theme.LipMuted).
		Render("avari-cluster-ctl • " + activeNode + " ") +
		lipgloss.NewStyle().Foreground(theme.LipCyan).Bold(true).Render("[production]")

	logo := ascii.RenderLogo()
	tips := ascii.RenderTipsBlock()

	clusterSummary := lipgloss.NewStyle().
		Foreground(theme.LipMuted).
		Render("Cluster: 1 Master (M0) • 4 Slaves (S1..S4) • 4 Protocols active (Press Tab or type command)")

	// Command input box
	cmdPrompt := lipgloss.NewStyle().Foreground(theme.LipCyan).Bold(true).Render("> ")
	var cmdBody string
	if commandInput == "" {
		cmdBody = lipgloss.NewStyle().Foreground(theme.LipMuted).Render("Type a command (/diag, /node add, /nodes, /updates) or press Enter...")
	} else {
		cmdBody = lipgloss.NewStyle().Foreground(theme.LipText).Bold(true).Render(commandInput) +
			lipgloss.NewStyle().Foreground(theme.LipGold).Blink(true).Render("█")
	}

	cmdBoxWidth := width - 6
	if cmdBoxWidth < 40 {
		cmdBoxWidth = 40
	}
	if cmdBoxWidth > 86 {
		cmdBoxWidth = 86
	}

	inputBox := theme.CommandBox.Width(cmdBoxWidth).Render(cmdPrompt + cmdBody)

	// Status bar
	healthStatus := "Cluster: HEALTHY • 0 conflicts"
	if !healthy {
		healthStatus = "Cluster: 1 WARNING / CONFLICT"
	}

	statusBar := components.RenderStatusBar(
		"~/avari-keys ("+activeNode+")",
		healthStatus,
		"v1.17.0 (100% active)",
		width-4,
	)

	content := lipgloss.JoinVertical(
		lipgloss.Left,
		headerTag,
		"",
		logo,
		"",
		tips,
		"",
		clusterSummary,
		"",
		inputBox,
		"",
		statusBar,
	)

	return lipgloss.NewStyle().
		Width(width).
		Height(height).
		Padding(1, 2).
		Render(content)
}

// Silence unused strings import
var _ = strings.TrimSpace
