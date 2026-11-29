package views

import (
	"fmt"
	"strings"

	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/ui/components"
	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/ui/theme"
	"github.com/charmbracelet/lipgloss"
)

// NodeItem represents a node in the cluster view
type NodeItem struct {
	Name        string
	Role        string // Master, Slave
	CountryCode string
	Address     string
	Protocols   string
	LatencyMs   int
	Status      string // Online, Degraded, Offline
	CascadeRole string // Ingress, Egress, Direct
}

// RenderNodesView renders the cluster topology view
func RenderNodesView(nodes []NodeItem, width, height int, activeNode string) string {
	if width <= 0 {
		width = 96
	}

	header := lipgloss.NewStyle().
		Foreground(theme.LipCyan).
		Bold(true).
		Render("Cluster Topology & Nodes") +
		lipgloss.NewStyle().Foreground(theme.LipMuted).Render(" • 1 Master • " + fmt.Sprintf("%d Slaves", len(nodes)-1))

	var rows []string
	for _, n := range nodes {
		var statusBadge string
		switch n.Status {
		case "Online":
			statusBadge = theme.BadgePass.Render(" ONLINE ")
		case "Degraded":
			statusBadge = theme.BadgeWarn.Render(" DEGRADED ")
		default:
			statusBadge = theme.BadgeFail.Render(" OFFLINE ")
		}

		roleStyle := theme.LipGold
		if n.Role == "Master" {
			roleStyle = theme.LipCyan
		}

		title := lipgloss.NewStyle().Foreground(roleStyle).Bold(true).Render(n.Name) +
			lipgloss.NewStyle().Foreground(theme.LipMuted).Render(fmt.Sprintf(" [%s, %s] • %s", n.Role, n.CountryCode, n.Address))

		meta := lipgloss.NewStyle().Foreground(theme.LipSec).Render(
			fmt.Sprintf("Protocols: %-28s | RTT: %3dms | Role: %s", n.Protocols, n.LatencyMs, n.CascadeRole),
		)

		row := fmt.Sprintf("%s  %s\n          %s", statusBadge, title, meta)
		rows = append(rows, row)
	}

	treeContent := strings.Join(rows, "\n\n")
	treeBox := theme.CardBox.Width(width - 6).Render(treeContent)

	hints := lipgloss.NewStyle().
		Foreground(theme.LipMuted).
		Render("Keys: [n] Add new node  •  [r] Refresh topology  •  [esc] Back to Mission Control")

	statusBar := components.RenderStatusBar(
		"~/avari-keys ("+activeNode+")",
		fmt.Sprintf("Active nodes: %d", len(nodes)),
		"Press Esc to return",
		width-4,
	)

	return lipgloss.JoinVertical(
		lipgloss.Left,
		header,
		"",
		treeBox,
		"",
		hints,
		"",
		statusBar,
	)
}
