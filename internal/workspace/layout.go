package workspace

import (
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/omarismail/terraform-plan-tui/internal/assistant"
)

// Layout, top to bottom: header (1) · tab bar (1) · active pane body (fills) ·
// [output pane] · status bar (1) · chat (1). This file owns the vertical split
// (relayout) and the View composition; the header lives here too.

const (
	headerHeight = 1
	tabBarHeight = 1
	statusHeight = 1
	chatHeight   = 1
	chromeHeight = headerHeight + tabBarHeight + statusHeight + chatHeight

	// outputMax caps the docked output pane height (title row included).
	outputMax = 10
)

// relayout recomputes the body/output split for the current terminal size and
// sizes every pane (inactive panes included, so a later tab switch is instant).
func (m *model) relayout() {
	body := m.height - chromeHeight
	if body < 1 {
		body = 1
	}
	outH, paneH := 0, body
	if m.output.open {
		oh := body * 30 / 100
		if oh > outputMax {
			oh = outputMax
		}
		if oh < 2 {
			oh = 2
		}
		// Only dock the output pane if the body can still spare two rows.
		if body-oh >= 2 {
			outH, paneH = oh, body-oh
		}
	}
	m.showOutput = outH >= 2
	m.outputH, m.bodyH = outH, paneH

	m.config.SetSize(m.width, paneH)
	m.state.SetSize(m.width, paneH)
	if m.plan != nil {
		m.plan.SetSize(m.width, paneH)
	}
	m.output.SetSize(m.width, outH)
	m.chat.setWidth(m.width)
}

// View composes the whole screen at exactly width×height.
func (m model) View() string {
	if !m.ready {
		return ""
	}
	if m.showHelp {
		return m.helpView()
	}
	var b strings.Builder
	b.WriteString(m.headerView())
	b.WriteByte('\n')
	b.WriteString(m.tabBarView())
	b.WriteByte('\n')
	b.WriteString(m.activePane().View())
	b.WriteByte('\n')
	if m.showOutput {
		b.WriteString(m.output.View(m.spinnerFrame()))
		b.WriteByte('\n')
	}
	b.WriteString(m.statusView())
	b.WriteByte('\n')
	b.WriteString(m.chat.View())
	return m.overlayChatMenu(b.String())
}

// overlayChatMenu paints the bottom overlay — the /coding agent picker or the
// chat completion dropdown — over the rows directly above the chat line (the
// status bar and, if needed, the bottom of the pane area). On terminals too
// short to hold it, the overlay is simply not drawn.
func (m model) overlayChatMenu(view string) string {
	var menu []string
	switch {
	case m.agentPicker >= 0:
		menu = m.agentPickerView()
	case m.chat.focused && m.chat.menuOpen():
		menu = m.chat.menuView(m.styles)
	default:
		return view
	}
	lines := strings.Split(view, "\n")
	// Keep at least the header, tab bar, and chat line intact.
	if len(menu) == 0 || len(lines) < len(menu)+3 {
		return view
	}
	copy(lines[len(lines)-1-len(menu):len(lines)-1], menu)
	return strings.Join(lines, "\n")
}

// agentPickerView renders the /coding selection rows: a title, one row per
// agent (selected row marked, the active agent labeled), and a key hint.
func (m model) agentPickerView() []string {
	rows := []string{padANSI(clipANSI(m.styles.title.Render("coding agent — prompts shell out to:"), m.width), m.width)}
	for i, a := range assistant.CodingAgents() {
		current := ""
		if a.Name == m.agent.Name {
			current = m.styles.dim.Render("  (current)")
		}
		var row string
		if i == m.agentPicker {
			row = m.styles.menuSel.Render("▸ "+a.Name) + "  " + m.styles.text.Render(a.Summary) + current
		} else {
			row = m.styles.dim.Render("  "+a.Name) + "  " + m.styles.faint.Render(a.Summary) + current
		}
		rows = append(rows, padANSI(clipANSI(row, m.width), m.width))
	}
	hint := m.styles.faint.Render("↑↓ select · enter apply · esc cancel")
	return append(rows, padANSI(clipANSI(hint, m.width), m.width))
}

// headerView renders the title, directory, terraform version, and the
// right-aligned activity indicator.
func (m model) headerView() string {
	left := m.styles.header.Render("tfaitui") + "  " + m.styles.text.Render(filepath.Base(m.dir))
	if m.tfVersion != "" {
		left += m.styles.dim.Render("  · terraform v" + m.tfVersion)
	}
	right := m.indicator()
	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return padANSI(clipANSI(left, m.width), m.width)
	}
	return left + strings.Repeat(" ", gap) + right
}

// indicator is the header's right-aligned status: what is running, or that the
// file watcher is live.
func (m model) indicator() string {
	switch {
	case m.run != nil:
		return m.styles.text.Render(m.spinnerFrame() + " " + string(m.run.Kind) + " running")
	case m.turn != nil:
		return m.styles.text.Render(m.spinnerFrame() + " " + m.turn.Agent.Name + " working")
	case m.watcher != nil:
		return m.styles.dim.Render("watching")
	}
	return ""
}

// spinnerFrame is the current spinner glyph.
func (m model) spinnerFrame() string { return m.spinner.View() }
