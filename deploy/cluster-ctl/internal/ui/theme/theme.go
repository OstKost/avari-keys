package theme

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Avari Brand Color Palette
const (
	ColorBase          = "#06141B" // Deep nocturnal teal
	ColorSurface       = "#0A1D26" // Card background
	ColorElevated      = "#102833" // Active/highlight background
	ColorInput         = "#0D222C" // Textbox background
	ColorBorder        = "#1C3945" // Structural borders
	ColorBorderSubtle  = "#142D37" // Dividers
	ColorGold          = "#D9B96E" // Signature Avari Gold
	ColorGoldLight     = "#F0D48D" // Gradient start (Light Gold)
	ColorGoldDark      = "#A98A48" // Bronze accent
	ColorCyan          = "#6EA8C4" // Accent Cyan (Gemini tone)
	ColorEmerald       = "#55C878" // Pass / Healthy
	ColorAmber         = "#E5B85C" // Warning
	ColorRose          = "#D96868" // Error / Clash
	ColorTextPrimary   = "#F2F0E8" // Warm parchment
	ColorTextSecondary = "#A8B4B7" // Subtle description
	ColorTextMuted     = "#718187" // Hints and footnotes
)

var (
	// Lipgloss Palette Wrappers
	LipBase     = lipgloss.Color(ColorBase)
	LipSurface  = lipgloss.Color(ColorSurface)
	LipElevated = lipgloss.Color(ColorElevated)
	LipBorder   = lipgloss.Color(ColorBorder)
	LipGold     = lipgloss.Color(ColorGold)
	LipCyan     = lipgloss.Color(ColorCyan)
	LipEmerald  = lipgloss.Color(ColorEmerald)
	LipAmber    = lipgloss.Color(ColorAmber)
	LipRose     = lipgloss.Color(ColorRose)
	LipText     = lipgloss.Color(ColorTextPrimary)
	LipMuted    = lipgloss.Color(ColorTextMuted)
	LipSec      = lipgloss.Color(ColorTextSecondary)

	// Container Styles
	AppContainer = lipgloss.NewStyle().
			Background(LipBase).
			Foreground(LipText).
			Padding(1, 2)

	CardBox = lipgloss.NewStyle().
		Background(LipSurface).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(LipBorder).
		Padding(1, 2)

	ActiveCardBox = lipgloss.NewStyle().
			Background(LipElevated).
			Border(lipgloss.RoundedBorder()).
			BorderForeground(LipGold).
			Padding(1, 2)

	// Prompt Box (in Gemini CLI style: rounded border with prominent chevron)
	CommandBox = lipgloss.NewStyle().
			Background(LipElevated).
			Border(lipgloss.RoundedBorder()).
			BorderForeground(LipGold).
			Padding(0, 1).
			MarginTop(1)

	// Status Bar Styles (3 zones: Left, Center, Right)
	StatusLeft = lipgloss.NewStyle().
			Foreground(LipCyan).
			Bold(true)

	StatusCenter = lipgloss.NewStyle().
			Foreground(LipEmerald).
			Bold(true)

	StatusRight = lipgloss.NewStyle().
			Foreground(LipGold)

	// Badges
	BadgePass = lipgloss.NewStyle().
			Background(lipgloss.Color("#0c2918")).
			Foreground(LipEmerald).
			Border(lipgloss.RoundedBorder()).
			BorderForeground(LipEmerald).
			Padding(0, 1).
			Bold(true)

	BadgeWarn = lipgloss.NewStyle().
			Background(lipgloss.Color("#2a1f0a")).
			Foreground(LipAmber).
			Border(lipgloss.RoundedBorder()).
			BorderForeground(LipAmber).
			Padding(0, 1).
			Bold(true)

	BadgeFail = lipgloss.NewStyle().
			Background(lipgloss.Color("#2d0d12")).
			Foreground(LipRose).
			Border(lipgloss.RoundedBorder()).
			BorderForeground(LipRose).
			Padding(0, 1).
			Bold(true)

	BadgeGold = lipgloss.NewStyle().
			Background(LipElevated).
			Foreground(LipGold).
			Border(lipgloss.RoundedBorder()).
			BorderForeground(LipGold).
			Padding(0, 1).
			Bold(true)
)

// RGB represents an RGB color triplet
type RGB struct {
	R, G, B float64
}

// HexToRGB parses a hex color string like #D9B96E
func HexToRGB(hex string) RGB {
	hex = strings.TrimPrefix(hex, "#")
	if len(hex) != 6 {
		return RGB{217, 185, 110}
	}
	r, _ := strconv.ParseInt(hex[0:2], 16, 64)
	g, _ := strconv.ParseInt(hex[2:4], 16, 64)
	b, _ := strconv.ParseInt(hex[4:6], 16, 64)
	return RGB{float64(r), float64(g), float64(b)}
}

// LerpRGB linearly interpolates between two RGB colors
func LerpRGB(a, b RGB, t float64) RGB {
	t = math.Max(0, math.Min(1, t))
	return RGB{
		R: a.R + (b.R-a.R)*t,
		G: a.G + (b.G-a.G)*t,
		B: a.B + (b.B-a.B)*t,
	}
}

// GradientString applies a horizontal multi-stop TrueColor gradient to text lines
func GradientString(lines []string, colors []string) string {
	if len(lines) == 0 {
		return ""
	}
	if len(colors) < 2 {
		return strings.Join(lines, "\n")
	}

	// Find max line width
	maxWidth := 0
	for _, l := range lines {
		if len(l) > maxWidth {
			maxWidth = len(l)
		}
	}
	if maxWidth == 0 {
		return ""
	}

	// Parse color stops
	stops := make([]RGB, len(colors))
	for i, c := range colors {
		stops[i] = HexToRGB(c)
	}

	numSegments := len(stops) - 1
	var sb strings.Builder

	for lineIdx, line := range lines {
		runes := []rune(line)
		for charIdx, r := range runes {
			if r == ' ' {
				sb.WriteRune(' ')
				continue
			}

			// Normalized position along the width [0, 1]
			t := float64(charIdx) / float64(maxWidth)
			segment := int(t * float64(numSegments))
			if segment >= numSegments {
				segment = numSegments - 1
			}

			localT := (t - float64(segment)/float64(numSegments)) * float64(numSegments)
			c := LerpRGB(stops[segment], stops[segment+1], localT)

			// ANSI 24-bit TrueColor foreground
			fmt.Fprintf(&sb, "\x1b[38;2;%d;%d;%dm%c\x1b[0m", int(c.R), int(c.G), int(c.B), r)
		}
		if lineIdx < len(lines)-1 {
			sb.WriteRune('\n')
		}
	}

	return sb.String()
}
