package workspace

import tea "github.com/charmbracelet/bubbletea"

// Pane is one tab of the workspace. Implementations are pointer types: SetSize
// and Update mutate in place (Update returns the receiver so the root can keep
// routing through the interface), while View, StatusLine, and CapturingInput
// read the current state.
type Pane interface {
	// Title is the tab label body, e.g. "Config" or "Plan*".
	Title() string
	// SetSize fixes the render size; View must then return exactly h lines,
	// each padded to w columns.
	SetSize(w, h int)
	// Update handles one message and returns the (same) pane plus any command.
	Update(msg tea.Msg) (Pane, tea.Cmd)
	// View renders the pane body at its current size.
	View() string
	// StatusLine is the selection context shown in the shared status bar.
	StatusLine() string
	// CapturingInput reports whether the pane owns raw typing (search or an
	// edit overlay). While true the root forwards keys here and skips every
	// global binding, so typing an address never fires a hotkey.
	CapturingInput() bool
}
