package ascii

import (
	"strings"

	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/ui/theme"
	"github.com/charmbracelet/lipgloss"
)

var rawLogoLines = []string{
	" █████╗ ██╗   ██╗ █████╗ ██████╗ ██╗",
	"██╔══██╗██║   ██║██╔══██╗██╔══██╗██║",
	"███████║██║   ██║███████║██████╔╝██║   K E Y S   O R C H E S T R A T O R",
	"██╔══██║╚██╗ ██╔╝██╔══██║██╔══██╗██║",
	"██║  ██║ ╚████╔╝ ██║  ██║██║  ██║██║   Cluster Management & Pre-Flight Engine",
	"╚═╝  ╚═╝  ╚═══╝  ╚═╝  ╚═╝╚═╝  ╚═╝╚═╝",
}

// Gradient stops: Cyan -> Emerald -> Light Gold -> Signature Avari Gold -> Deep Bronze
var brandGradientStops = []string{
	theme.ColorCyan,
	theme.ColorEmerald,
	theme.ColorGoldLight,
	theme.ColorGold,
	theme.ColorGoldDark,
}

// RenderLogo renders the 3D-styled Avari Keys logo with TrueColor gradient and chevron
func RenderLogo() string {
	chevron := lipgloss.NewStyle().
		Foreground(theme.LipCyan).
		Bold(true).
		Render("> ")

	renderedArt := theme.GradientString(rawLogoLines, brandGradientStops)
	artLines := strings.Split(renderedArt, "\n")

	// Prepend chevron to the first line and align remaining lines
	for i := range artLines {
		if i == 0 {
			artLines[i] = chevron + artLines[i]
		} else {
			artLines[i] = "  " + artLines[i]
		}
	}

	return strings.Join(artLines, "\n")
}

// RenderTipsBlock renders Gemini-style getting started tips
func RenderTipsBlock() string {
	title := lipgloss.NewStyle().
		Foreground(theme.LipGold).
		Bold(true).
		Render("Tips for managing your cluster:")

	step1 := lipgloss.NewStyle().
		Foreground(theme.LipText).
		Render("1. ") +
		lipgloss.NewStyle().Foreground(theme.LipCyan).Bold(true).Render("/diag") +
		lipgloss.NewStyle().Foreground(theme.LipSec).Render(" — audit ports, subnets, and processes for collisions.")

	step2 := lipgloss.NewStyle().
		Foreground(theme.LipText).
		Render("2. ") +
		lipgloss.NewStyle().Foreground(theme.LipCyan).Bold(true).Render("/node add") +
		lipgloss.NewStyle().Foreground(theme.LipSec).Render(" — bootstrap & join a new VPS to the cluster in 60s.")

	step3 := lipgloss.NewStyle().
		Foreground(theme.LipText).
		Render("3. ") +
		lipgloss.NewStyle().Foreground(theme.LipCyan).Bold(true).Render("/split") +
		lipgloss.NewStyle().Foreground(theme.LipSec).Render(" — configure Ingress M0 split (RU direct + EU cascade).")

	step4 := lipgloss.NewStyle().
		Foreground(theme.LipText).
		Render("4. ") +
		lipgloss.NewStyle().Foreground(theme.LipCyan).Bold(true).Render("/help") +
		lipgloss.NewStyle().Foreground(theme.LipSec).Render(" — show all available CLI flags and TUI shortcuts.")

	return lipgloss.JoinVertical(
		lipgloss.Left,
		title,
		step1,
		step2,
		step3,
		step4,
	)
}
