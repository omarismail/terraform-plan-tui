package workspace

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/omarismail/terraform-plan-tui/internal/tfplan"
	"github.com/omarismail/terraform-plan-tui/internal/ui"
)

// The Plan pane hosts the existing plan explorer in embedded mode: it forwards
// keys and sizing to ui.Model and reads the selection context back for the
// shared status bar. It appears after a plan with changes and is removed after
// a successful apply; a file change marks it stale (Title becomes "Plan*").

type planPane struct {
	ui    ui.Model
	graph *tfplan.Graph
	stale bool
}

// newPlanPane builds a Plan pane around a parsed plan graph.
func newPlanPane(g *tfplan.Graph) *planPane {
	return &planPane{ui: ui.NewEmbedded(g), graph: g}
}

// Title is "Plan", or "Plan*" once the plan is stale.
func (p *planPane) Title() string {
	if p.stale {
		return "Plan*"
	}
	return "Plan"
}

// SetSize forwards sizing to the embedded explorer (which ignores WindowSizeMsg).
func (p *planPane) SetSize(w, h int) { p.ui.SetSize(w, h) }

// Update forwards the message to the embedded explorer.
func (p *planPane) Update(msg tea.Msg) (Pane, tea.Cmd) {
	nm, cmd := p.ui.Update(msg)
	p.ui = nm.(ui.Model)
	return p, cmd
}

// View renders the embedded explorer body.
func (p *planPane) View() string { return p.ui.View() }

// StatusLine is the explorer's selection context.
func (p *planPane) StatusLine() string { return p.ui.ContextLine() }

// CapturingInput is true while the explorer's search input is focused.
func (p *planPane) CapturingInput() bool { return p.ui.Searching() }
