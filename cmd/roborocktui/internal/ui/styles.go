package ui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// darkBackground is whether the terminal's background is dark. Run finds out
// before the program starts.
var darkBackground = true

// adaptive is a color with variants for light and dark terminals. It picks one
// when rendered, so that the styles can be variables.
type adaptive struct{ light, dark color.Color }

// RGBA implements color.Color.
func (c adaptive) RGBA() (r, g, b, a uint32) {
	if darkBackground {
		return c.dark.RGBA()
	}
	return c.light.RGBA()
}

var (
	accent = adaptive{lipgloss.Color("#C4201D"), lipgloss.Color("#FF5A4F")}
	green  = adaptive{lipgloss.Color("#1C7C4D"), lipgloss.Color("#4CD88A")}
	yellow = adaptive{lipgloss.Color("#96690A"), lipgloss.Color("#F2C14E")}
	muted  = adaptive{lipgloss.Color("#6B6B6B"), lipgloss.Color("#8A8A8A")}

	titleStyle    = lipgloss.NewStyle().Bold(true).Foreground(accent)
	headingStyle  = lipgloss.NewStyle().Bold(true)
	selectedStyle = lipgloss.NewStyle().Bold(true).Foreground(accent)
	mutedStyle    = lipgloss.NewStyle().Foreground(muted)
	errorStyle    = lipgloss.NewStyle().Bold(true).Foreground(accent)
	goodStyle     = lipgloss.NewStyle().Foreground(green)
	warnStyle     = lipgloss.NewStyle().Foreground(yellow)
)

// box draws a border around body. Width and height include the border.
func box(body string, width, height int, focused bool) string {
	border := color.Color(muted)
	if focused {
		border = accent
	}
	lines := strings.Split(body, "\n")
	if rows := height - 2; len(lines) > rows {
		lines = lines[:max(rows, 0)]
	}
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, width-4, "…")
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(border).
		Padding(0, 1).Width(width).Height(height).Render(strings.Join(lines, "\n"))
}

// bar draws a gauge of a percentage.
func bar(percent, width int) string {
	style := goodStyle
	switch {
	case percent <= 10:
		style = errorStyle
	case percent <= 30:
		style = warnStyle
	}
	full := min(max(percent*width/100, 0), width)
	return style.Render(strings.Repeat("█", full)) + mutedStyle.Render(strings.Repeat("░", width-full))
}

// column pads or cuts s to a width.
func column(s string, width int) string {
	s = ansi.Truncate(s, width-1, "…")
	return s + strings.Repeat(" ", max(width-ansi.StringWidth(s), 0))
}
