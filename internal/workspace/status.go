package workspace

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// The status bar shows either a transient flash message (posted by actions and
// cleared after a few seconds) or the active pane's selection context on the
// left with the idle key hint right-aligned.

// statusView renders the status bar padded to width.
func (m model) statusView() string {
	if m.flash != "" {
		st := m.styles.flashOK
		if m.flashErr {
			st = m.styles.flashErr
		}
		return padANSI(clipANSI(st.Render(m.flash), m.width), m.width)
	}
	left := m.activePane().StatusLine()
	hint := m.styles.faint.Render(idleHint)
	gap := m.width - lipgloss.Width(left) - lipgloss.Width(hint)
	if gap < 2 {
		return padANSI(clipANSI(left, m.width), m.width)
	}
	return left + strings.Repeat(" ", gap) + hint
}
