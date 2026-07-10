package ui

import "github.com/omarismail/terraform-plan-tui/internal/tfplan"

// Embedded mode hosts the plan explorer inside another Bubble Tea program
// (the workspace Plan pane): View renders body-only (no header/footer chrome),
// Update ignores tea.WindowSizeMsg / q / ctrl+c / '?', and the host reads the
// selection context via ContextLine. All other keys work exactly as in
// standalone mode; while search is active it renders as the last body line.

// NewEmbedded builds a plan explorer that renders body-only and is sized
// exclusively via SetSize.
func NewEmbedded(g *tfplan.Graph) Model {
	m := New(g)
	m.embedded = true
	return m
}

// SetSize fixes the render size. The host owns sizing: embedded Update drops
// tea.WindowSizeMsg, so this is the only way an embedded model is resized.
func (m *Model) SetSize(w, h int) {
	m.width, m.height = w, h
	m.ready = true
	m.grid.SetSize(w, m.bodyHeight())
}

// Searching reports whether the '/' search input is focused — the host must
// route keys here unfiltered while true.
func (m Model) Searching() bool { return m.searching }

// ContextLine is the selection summary (footer line 2 in standalone mode) for
// the host's status bar. Unclipped; the host owns its width.
func (m Model) ContextLine() string { return m.renderContext() }

// searchLineVisible reports whether embedded mode reserves the last body line
// for the search input or its no-match message.
func (m Model) searchLineVisible() bool {
	return m.embedded && (m.searching || m.searchMsg != "")
}

// renderSearchLine is the embedded stand-in for the footer's bottom line: the
// live search input, or the no-match message after a failed jump.
func (m Model) renderSearchLine() string {
	var bottom string
	if m.searching {
		bottom = m.search.View()
	} else {
		bottom = m.styles.del.Render(m.searchMsg) + m.styles.faint.Render("   (press / to search again)")
	}
	return pad(clipANSI(bottom, m.width), m.width)
}
