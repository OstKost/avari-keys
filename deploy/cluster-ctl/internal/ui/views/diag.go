package views

import (
	"fmt"
	"strings"

	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/conflict"
	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/ui/components"
	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/ui/theme"
	"github.com/charmbracelet/lipgloss"
)

// RenderDiagView renders the dual-column pre-flight conflict audit screen
func RenderDiagView(report *conflict.AnalysisReport, width, height int, activeNode string, notification string) string {
	if width <= 0 {
		width = 96
	}

	timeStr := "now"
	if report.RawProbe != nil {
		timeStr = report.RawProbe.CheckedAt.Format("15:04:05")
	}

	header := lipgloss.NewStyle().
		Foreground(theme.LipCyan).
		Bold(true).
		Render("Audit & Pre-Flight Engine") +
		lipgloss.NewStyle().Foreground(theme.LipMuted).Render(" • "+activeNode+" • "+timeStr)

	// Left Column: Probe telemetry + Diagnosed Issues
	var lines []string

	if report.RawProbe != nil {
		lines = append(lines, lipgloss.NewStyle().Foreground(theme.LipGold).Bold(true).Render("Network Ports & Sockets:"))
		for _, p := range report.RawProbe.Ports {
			var pBadge string
			var desc string
			if p.InUse {
				pBadge = theme.BadgeWarn.Render(" IN USE ")
				desc = fmt.Sprintf("Port %d/%s bound to %s", p.Port, strings.ToUpper(p.Protocol), p.ProcessName)
			} else {
				pBadge = theme.BadgePass.Render(" FREE   ")
				desc = fmt.Sprintf("Port %d/%s available for cluster service", p.Port, strings.ToUpper(p.Protocol))
			}
			lines = append(lines, fmt.Sprintf("%s %s", pBadge, desc))
		}

		lines = append(lines, "")
		lines = append(lines, lipgloss.NewStyle().Foreground(theme.LipGold).Bold(true).Render("Subnets & Routing:"))
		for _, s := range report.RawProbe.Subnets {
			var sBadge string
			var desc string
			if s.HasCollision {
				sBadge = theme.BadgeFail.Render(" CLASH  ")
				desc = fmt.Sprintf("CIDR %s overlaps with host %s", s.RequestedCIDR, s.CollidesWith)
			} else {
				sBadge = theme.BadgePass.Render(" PASS   ")
				desc = fmt.Sprintf("CIDR %s is clear of local interface clashes", s.RequestedCIDR)
			}
			lines = append(lines, fmt.Sprintf("%s %s", sBadge, desc))
		}
	}

	lines = append(lines, "")
	if len(report.Issues) > 0 {
		collTitle := lipgloss.NewStyle().Foreground(theme.LipRose).Bold(true).Render("⚠️  Detected Collisions & Required Actions:")
		lines = append(lines, collTitle)
		for _, issue := range report.Issues {
			var sBadge string
			if issue.Severity == conflict.SeverityError {
				sBadge = theme.BadgeFail.Render(" ERROR ")
			} else {
				sBadge = theme.BadgeWarn.Render(" WARN  ")
			}
			iRow := fmt.Sprintf("%s %s\n      Fix: %s",
				sBadge,
				lipgloss.NewStyle().Foreground(theme.LipText).Bold(true).Render(issue.Title),
				lipgloss.NewStyle().Foreground(theme.LipGold).Render(issue.Recommendation),
			)
			lines = append(lines, iRow)
		}
	} else {
		passTitle := lipgloss.NewStyle().Foreground(theme.LipEmerald).Render("✓  Zero port, subnet, or routing collisions detected. All invariants OK.")
		lines = append(lines, passTitle)
	}

	leftColWidth := (width * 62) / 100
	if leftColWidth < 46 {
		leftColWidth = 46
	}
	leftContent := lipgloss.NewStyle().
		Width(leftColWidth).
		BorderStyle(lipgloss.RoundedBorder()).
		BorderForeground(theme.LipBorder).
		Padding(1, 2).
		Render(strings.Join(lines, "\n"))

	// Right Column: Summary Card & Action Menu
	var statusBadge string
	switch report.OverallStatus {
	case "HEALTHY":
		statusBadge = theme.BadgePass.Render(" STATUS: HEALTHY ")
	case "WARNINGS":
		statusBadge = theme.BadgeWarn.Render(" STATUS: WARNINGS ")
	default:
		statusBadge = theme.BadgeFail.Render(" STATUS: COLLISIONS ")
	}

	summaryCard := lipgloss.JoinVertical(
		lipgloss.Left,
		statusBadge,
		"",
		fmt.Sprintf("Total Issues:   %d", report.TotalIssues),
		fmt.Sprintf("Error Clashes:  %d", report.ErrorCount),
		fmt.Sprintf("Warnings:       %d", report.WarningCount),
	)

	actionsCard := lipgloss.JoinVertical(
		lipgloss.Left,
		lipgloss.NewStyle().Foreground(theme.LipGold).Bold(true).Render("Available Actions:"),
		"",
		lipgloss.NewStyle().Foreground(theme.LipCyan).Bold(true).Render("[a] ") +
			lipgloss.NewStyle().Foreground(theme.LipText).Render("Auto-Fix Detected Issues"),
		lipgloss.NewStyle().Foreground(theme.LipCyan).Bold(true).Render("[j] ") +
			lipgloss.NewStyle().Foreground(theme.LipText).Render("Export AI JSON (/tmp/avari-diag.json)"),
		lipgloss.NewStyle().Foreground(theme.LipCyan).Bold(true).Render("[r] ") +
			lipgloss.NewStyle().Foreground(theme.LipText).Render("Re-run Audit"),
		lipgloss.NewStyle().Foreground(theme.LipCyan).Bold(true).Render("[b] ") +
			lipgloss.NewStyle().Foreground(theme.LipText).Render("Back to Mission Control (Esc)"),
	)

	if notification != "" {
		actionsCard = lipgloss.JoinVertical(
			lipgloss.Left,
			actionsCard,
			"",
			lipgloss.NewStyle().Foreground(theme.LipEmerald).Bold(true).Render(notification),
		)
	}

	rightColWidth := width - leftColWidth - 8
	if rightColWidth < 28 {
		rightColWidth = 28
	}

	rightContent := lipgloss.JoinVertical(
		lipgloss.Left,
		theme.CardBox.Width(rightColWidth).Render(summaryCard),
		"",
		theme.ActiveCardBox.Width(rightColWidth).Render(actionsCard),
	)

	mainSplit := lipgloss.JoinHorizontal(lipgloss.Top, leftContent, "  ", rightContent)

	statusBar := components.RenderStatusBar(
		"~/avari-keys ("+activeNode+")",
		"Audit complete",
		"Press Esc to return",
		width-4,
	)

	return lipgloss.JoinVertical(
		lipgloss.Left,
		header,
		"",
		mainSplit,
		"",
		statusBar,
	)
}
