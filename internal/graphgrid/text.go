package graphgrid

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Private copies of the text mechanics the grid renderer needs (internal/ui
// keeps its own for its list mode and chrome). Nothing here makes rendering
// decisions; it just measures and shapes strings.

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

// centerPad centers s within width, clipping if it does not fit.
func centerPad(s string, w int) string {
	n := len([]rune(s))
	if n >= w {
		return clip(s, w)
	}
	left := (w - n) / 2
	right := w - n - left
	return strings.Repeat(" ", left) + s + strings.Repeat(" ", right)
}

// padANSI right-pads a possibly-ANSI string to a display width (clipping if longer).
func padANSI(s string, width int) string {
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

// scrollFor returns a top line offset that keeps [selStart, selStart+selH)
// visible within a window of the given height over a total number of lines.
func scrollFor(selStart, selH, total, height int) int {
	if total <= height {
		return 0
	}
	scroll := selStart - 1
	if scroll < 0 {
		scroll = 0
	}
	if selStart+selH > scroll+height {
		scroll = selStart + selH - height
	}
	if scroll > total-height {
		scroll = total - height
	}
	if scroll < 0 {
		scroll = 0
	}
	return scroll
}
