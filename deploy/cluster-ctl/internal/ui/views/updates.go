package views

import (
	"fmt"
	"strings"

	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/ui/components"
	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/ui/theme"
	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/updates"
	"github.com/charmbracelet/lipgloss"
)

// RenderUpdatesView renders the component release version status screen
func RenderUpdatesView(componentsList []updates.ComponentVersion, width, height int, activeNode string) string {
	if width <= 0 {
		width = 96
	}

	header := lipgloss.NewStyle().
		Foreground(theme.LipCyan).
		Bold(true).
		Render("Cluster Components & Release Updates") +
		lipgloss.NewStyle().Foreground(theme.LipMuted).Render(" • " + activeNode)

	var rows []string
	for _, c := range componentsList {
		var badge string
		if c.UpdateAvailable {
			badge = theme.BadgeWarn.Render(" UPDATE ")
		} else {
			badge = theme.BadgePass.Render(" UP TO DATE ")
		}

		name := lipgloss.NewStyle().Foreground(theme.LipGold).Bold(true).Render(fmt.Sprintf("%-14s", c.Name))
		versions := lipgloss.NewStyle().Foreground(theme.LipText).Render(
			fmt.Sprintf("Installed: %-15s | Latest: %-12s | Repo: %s", c.Installed, c.Latest, c.Repo),
		)

		rows = append(rows, fmt.Sprintf("%s %s %s", badge, name, versions))
	}

	boxContent := strings.Join(rows, "\n\n")
	box := theme.CardBox.Width(width - 6).Render(boxContent)

	hints := lipgloss.NewStyle().
		Foreground(theme.LipMuted).
		Render("Keys: [u] Check for updates  •  [esc] Back to Mission Control")

	statusBar := components.RenderStatusBar(
		"~/avari-keys ("+activeNode+")",
		"Components audit",
		"Press Esc to return",
		width-4,
	)

	return lipgloss.JoinVertical(
		lipgloss.Left,
		header,
		"",
		box,
		"",
		hints,
		"",
		statusBar,
	)
}
