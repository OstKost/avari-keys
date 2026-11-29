package report

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/conflict"
	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/ui/theme"
	"github.com/charmbracelet/lipgloss"
)

// RenderJSON serializes the analysis report into formatted JSON for AI agents
func RenderJSON(report *conflict.AnalysisReport) (string, error) {
	bytes, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return "", err
	}
	return string(bytes), nil
}

// RenderTerminal creates an interactive human-readable Lip Gloss styled view
func RenderTerminal(report *conflict.AnalysisReport) string {
	if report == nil {
		return "Нет данных для отчета"
	}

	var sections []string

	// Header Badge
	var statusBadge string
	switch report.OverallStatus {
	case "HEALTHY":
		statusBadge = theme.BadgePass.Render("✓ СИСТЕМА ИСПРАВНА • 0 КОЛЛИЗИЙ")
	case "WARNINGS":
		statusBadge = theme.BadgeWarn.Render(fmt.Sprintf("⚠ НАЙДЕНЫ ПРЕДУПРЕЖДЕНИЯ (%d)", report.WarningCount))
	default:
		statusBadge = theme.BadgeFail.Render(fmt.Sprintf("✗ ОБНАРУЖЕНЫ КОЛЛИЗИИ (%d)", report.ErrorCount))
	}

	header := lipgloss.JoinHorizontal(
		lipgloss.Center,
		lipgloss.NewStyle().Foreground(theme.LipGold).Bold(true).Render("ПРЕДПОЛЕТНАЯ ДИАГНОСТИКА УЗЛА: "),
		statusBadge,
	)
	sections = append(sections, header, "")

	// Node telemetry summary
	if report.RawProbe != nil {
		nodeInfo := fmt.Sprintf(
			"Хост: %s | ОС: %s | Время: %s",
			report.RawProbe.Host,
			report.RawProbe.OS,
			report.RawProbe.CheckedAt.Format("15:04:05 UTC"),
		)
		sections = append(sections, lipgloss.NewStyle().Foreground(theme.LipMuted).Render(nodeInfo), "")
	}

	// Issues List
	if len(report.Issues) == 0 {
		emptyMsg := lipgloss.NewStyle().
			Foreground(theme.LipEmerald).
			Render("Все порты (443, 80, 51820, 28443), подсети и службы проверены. Конфликтов не обнаружено.")
		sections = append(sections, theme.CardBox.Render(emptyMsg))
	} else {
		for i, issue := range report.Issues {
			var badge string
			switch issue.Severity {
			case conflict.SeverityError:
				badge = theme.BadgeFail.Render("ERROR")
			case conflict.SeverityWarning:
				badge = theme.BadgeWarn.Render("WARN")
			default:
				badge = theme.BadgeGold.Render("INFO")
			}

			titleLine := lipgloss.JoinHorizontal(
				lipgloss.Center,
				badge,
				" ",
				lipgloss.NewStyle().Foreground(theme.LipText).Bold(true).Render(issue.Title),
			)

			desc := lipgloss.NewStyle().Foreground(theme.LipSec).Render(issue.Description)
			recTitle := lipgloss.NewStyle().Foreground(theme.LipGold).Bold(true).Render("💡 Рекомендация: ")
			rec := lipgloss.NewStyle().Foreground(theme.LipText).Render(issue.Recommendation)

			content := lipgloss.JoinVertical(
				lipgloss.Left,
				titleLine,
				desc,
				lipgloss.JoinHorizontal(lipgloss.Left, recTitle, rec),
			)

			if issue.CanAutoFix && issue.AutoFixCommand != "" {
				fixLine := lipgloss.NewStyle().
					Foreground(theme.LipCyan).
					Render(fmt.Sprintf("⚡ Auto-Fix доступен: %s", issue.AutoFixCommand))
				content = lipgloss.JoinVertical(lipgloss.Left, content, fixLine)
			}

			boxStyle := theme.CardBox
			if issue.Severity == conflict.SeverityError {
				boxStyle = boxStyle.BorderForeground(theme.LipRose)
			} else if issue.Severity == conflict.SeverityWarning {
				boxStyle = boxStyle.BorderForeground(theme.LipAmber)
			}

			sections = append(sections, boxStyle.Render(content))
			if i < len(report.Issues)-1 {
				sections = append(sections, "")
			}
		}
	}

	return strings.Join(sections, "\n")
}
