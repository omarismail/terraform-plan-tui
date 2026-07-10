package workspace

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Low-level text mechanics for the workspace chrome and panes: rune-width
// clipping/padding and ANSI-aware width handling. Nothing here makes rendering
// decisions; it just measures and shapes strings. (Private to the package, as
// internal/ui and internal/graphgrid keep their own copies.)

// clip truncates s to a max display width (rune-based), appending … when cut.
func clip(s string, width int) string {
	if width <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= width {
		return s
	}
	if width == 1 {
		return "…"
	}
	return string(r[:width-1]) + "…"
}

// clipANSI truncates a possibly-ANSI-styled string to a display width.
func clipANSI(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= width {
		return s
	}
	return lipgloss.NewStyle().MaxWidth(width).Render(s)
}

// padANSI right-pads a possibly-ANSI string to a display width (clipping if longer).
func padANSI(s string, width int) string {
	if width <= 0 {
		return ""
	}
	dw := lipgloss.Width(s)
	if dw > width {
		return lipgloss.NewStyle().MaxWidth(width).Render(s)
	}
	if dw < width {
		return s + strings.Repeat(" ", width-dw)
	}
	return s
}

// padLines pads/truncates to exactly n rows and right-pads each row to width.
func padLines(lines []string, n, width int) string {
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		if i < len(lines) {
			out = append(out, padANSI(lines[i], width))
		} else {
			out = append(out, strings.Repeat(" ", width))
		}
	}
	return strings.Join(out, "\n")
}

// errShort reduces an error to its first line, for inline display.
func errShort(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// centerBlock centers a single dimmed message in a width×height block; the
// panes use it for their empty and error states.
func centerBlock(msg string, height, width int, style lipgloss.Style) string {
	text := clip(msg, width)
	left := (width - len([]rune(text))) / 2
	if left < 0 {
		left = 0
	}
	line := strings.Repeat(" ", left) + style.Render(text)
	mid := height / 2
	lines := make([]string, height)
	for i := range lines {
		if i == mid {
			lines[i] = padANSI(line, width)
		} else {
			lines[i] = strings.Repeat(" ", width)
		}
	}
	return strings.Join(lines, "\n")
}
