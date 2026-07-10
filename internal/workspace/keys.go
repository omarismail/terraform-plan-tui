package workspace

// keys.go collects the workspace keymap in one place: the idle status-bar hint
// and the reference tables the help overlay renders. Key handling itself lives
// in workspace.go (root routing) and each pane's Update.

// idleHint is the suffix appended to the status bar when no flash is showing.
const idleHint = "v validate · p plan · a apply · : chat · ? help"

// keyHelp is one row of the help overlay: a key (or key group) and what it does.
type keyHelp struct {
	keys string
	desc string
}

// globalKeys are the bindings active on every pane (unless a pane is capturing
// raw input for search or an edit).
var globalKeys = []keyHelp{
	{"v / p / a", "terraform validate / plan / apply"},
	{"1 2 3", "jump to Config / State / Plan tab"},
	{"tab / shift+tab", "cycle tabs"},
	{": or i", "focus the chat box"},
	{"?", "toggle this help"},
	{"esc", "close help, then dismiss a finished output pane"},
	{"q / ctrl+c", "quit (confirm while apply/plan is running)"},
}

// paneKeys are the per-pane bindings, grouped by pane title.
var paneKeys = []struct {
	pane string
	rows []keyHelp
}{
	{"Config", []keyHelp{
		{"↑↓←→ / hjkl", "move between cards (←→ follow dependencies)"},
		{"space", "expand / collapse the selected object"},
		{"x", "collapse everything"},
		{"e", "edit the selected object's attributes"},
		{"/", "search by address"},
	}},
	{"State", []keyHelp{
		{"↑↓←→ / hjkl", "move between resources"},
		{"space", "expand / collapse instance values"},
		{"[ / ]", "cycle instances of the selected block"},
	}},
	{"Plan", []keyHelp{
		{"space", "expand the selected change's diff"},
		{"t / n / u", "list mode / changes-only / show unchanged"},
		{"x", "collapse all"},
		{"[ / ]", "cycle instances"},
		{"/", "search by address"},
	}},
}
