package workspace

import (
	"fmt"

	"github.com/omarismail/terraform-plan-tui/internal/assistant"
)

// The help overlay lists the global and per-pane keys, the slash commands, and
// the two intentional output-pane behaviors, filling the whole screen. '?'
// toggles it and esc closes it.

// helpView renders the help overlay at the full terminal size.
func (m model) helpView() string {
	lines := []string{m.styles.header.Render("tfaitui — keys"), ""}

	lines = append(lines, m.styles.text.Render("Global"))
	for _, k := range globalKeys {
		lines = append(lines, m.helpRow(k))
	}
	lines = append(lines, "")

	for _, pk := range paneKeys {
		lines = append(lines, m.styles.text.Render(pk.pane))
		for _, k := range pk.rows {
			lines = append(lines, m.helpRow(k))
		}
		lines = append(lines, "")
	}

	lines = append(lines, m.styles.text.Render("Chat & slash commands"))
	for _, c := range assistant.Commands() {
		lines = append(lines, m.styles.dim.Render(fmt.Sprintf("  /%-8s %s", c.Name, c.Summary)))
	}
	lines = append(lines,
		m.styles.faint.Render("  prompts run headless on the /coding selection (current: "+m.agent.Name+");"),
		m.styles.faint.Render("  all commands except /coding are placeholders today."),
		"")

	lines = append(lines,
		m.styles.faint.Render("The output pane stays open on failure (esc to dismiss);"),
		m.styles.faint.Render("slash-command output is a sticky placeholder (esc to dismiss)."),
		"",
		m.styles.faint.Render("esc / ? to close"),
	)
	return padLines(lines, m.height, m.width)
}

// helpRow renders one key/description row.
func (m model) helpRow(k keyHelp) string {
	return "  " + padANSI(m.styles.text.Render(k.keys), 20) + m.styles.dim.Render(k.desc)
}
