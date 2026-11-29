package components

import (
	"strings"

	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/ui/theme"
	"github.com/charmbracelet/lipgloss"
)

// RenderStatusBar renders a 3-zone status bar (Left, Center, Right) across width
func RenderStatusBar(left, center, right string, width int) string {
	if width < 40 {
		width = 80
	}

	leftStyled := theme.StatusLeft.Render(left)
	centerStyled := theme.StatusCenter.Render(center)
	rightStyled := theme.StatusRight.Render(right)

	leftLen := lipgloss.Width(leftStyled)
	centerLen := lipgloss.Width(centerStyled)
	rightLen := lipgloss.Width(rightStyled)

	totalContentLen := leftLen + centerLen + rightLen
	availableSpace := width - totalContentLen - 4

	if availableSpace < 2 {
		return lipgloss.JoinHorizontal(lipgloss.Top, leftStyled, " | ", centerStyled, " | ", rightStyled)
	}

	spaceLeft := availableSpace / 2
	spaceRight := availableSpace - spaceLeft

	gap1 := strings.Repeat(" ", spaceLeft)
	gap2 := strings.Repeat(" ", spaceRight)

	barContent := lipgloss.JoinHorizontal(lipgloss.Top, leftStyled, gap1, centerStyled, gap2, rightStyled)

	return lipgloss.NewStyle().
		Width(width).
		BorderTop(true).
		BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(theme.LipBorder).
		PaddingTop(0).
		MarginTop(1).
		Render(barContent)
}
