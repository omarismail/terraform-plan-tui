package workspace

import (
	"github.com/omarismail/terraform-plan-tui/internal/tfconfig"
	"github.com/omarismail/terraform-plan-tui/internal/tfplan"
	"github.com/omarismail/terraform-plan-tui/internal/tfstate"
)

// Every workspace-owned tea.Msg lives here. The runner/watcher/assistant
// messages (tfrun.EventMsg, assistant.TurnMsg, tfwatch.ChangedMsg,
// spinner.TickMsg) are defined by their own packages and handled by the root
// Update alongside these.

// configLoadedMsg carries the result of an async tfconfig.Load: a fresh graph,
// or an error (no .tf files / unreadable dir) that the Config pane renders.
type configLoadedMsg struct {
	graph *tfconfig.Graph
	err   error
}

// stateLoadedMsg carries the result of `terraform show -json` + tfstate.Parse.
type stateLoadedMsg struct {
	state *tfstate.State
	err   error
}

// planParsedMsg carries the result of `terraform show -json <planfile>` +
// tfplan.Parse after a successful plan run. id echoes the model's parse
// generation so a result from a superseded parse is dropped, never installed.
type planParsedMsg struct {
	graph *tfplan.Graph
	err   error
	id    int
}

// configEditedMsg is emitted by the Config pane's edit overlay after a
// successful SetAttribute; the root flashes and kicks an immediate reload.
type configEditedMsg struct {
	addr string
	attr string
}

// flashClearMsg clears the status-bar flash if it is still the one that was
// posted (matched by id, so a newer flash is not wiped early).
type flashClearMsg struct{ id int }

// quitDisarmMsg re-locks the quit confirmation after its window elapses.
type quitDisarmMsg struct{ id int }
