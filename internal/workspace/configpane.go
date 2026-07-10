package workspace

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/omarismail/terraform-plan-tui/internal/assistant"
	"github.com/omarismail/terraform-plan-tui/internal/graphgrid"
	"github.com/omarismail/terraform-plan-tui/internal/tfconfig"
)

// The Config pane renders the .tf files as a layered dependency graph over the
// shared graphgrid widget, with expandable cards, address search, and an edit
// overlay. It is the pane's own graphgrid.Delegate (appearance + filtering).

// configNode adapts a *tfconfig.Node to graphgrid.Node (ID = address).
type configNode struct{ n *tfconfig.Node }

func (c configNode) ID() string        { return c.n.Addr }
func (c configNode) DepsOut() []string { return c.n.DepsOut }
func (c configNode) DepsIn() []string  { return c.n.DepsIn }

// configNodeOf unwraps the adapter (nil-safe).
func configNodeOf(n graphgrid.Node) *tfconfig.Node {
	if n == nil {
		return nil
	}
	return n.(configNode).n
}

// newConfigGrid mirrors a config graph's layers into a graphgrid.Grid.
func newConfigGrid(g *tfconfig.Graph) graphgrid.Grid {
	if g == nil {
		return graphgrid.Grid{}
	}
	cols := make([][]graphgrid.Node, len(g.Layers))
	for c, layer := range g.Layers {
		col := make([]graphgrid.Node, len(layer))
		for r, n := range layer {
			col[r] = configNode{n}
		}
		cols[c] = col
	}
	return graphgrid.Grid{Columns: cols}
}

type configPane struct {
	dir     string
	graph   *tfconfig.Graph
	loadErr error

	grid     graphgrid.Model
	expanded map[string]bool

	searching bool
	search    textinput.Model
	searchMsg string

	editor editorModel

	w, h   int
	styles styles
}

// newConfigPane builds an empty Config pane (populated by setGraph).
func newConfigPane(dir string, s styles) *configPane {
	ti := textinput.New()
	ti.Prompt = "/"
	ti.Placeholder = "type part of an address, enter to jump"
	ti.CharLimit = 160
	return &configPane{
		dir:      dir,
		styles:   s,
		search:   ti,
		expanded: map[string]bool{},
		editor:   newEditor(s),
	}
}

// setGraph swaps in a freshly loaded graph, preserving the selection by address
// (falling back to the first visible node) and the expand state (keyed by
// address, so it survives reloads). err records a load failure / empty dir.
func (p *configPane) setGraph(g *tfconfig.Graph, err error) {
	prev := ""
	if n := configNodeOf(p.grid.Selected()); n != nil {
		prev = n.Addr
	}
	p.graph, p.loadErr = g, err
	p.grid = graphgrid.New(newConfigGrid(g))
	if p.hasGraph() {
		if prev == "" || !p.grid.Select(prev, p) {
			p.grid.Col, p.grid.Row = p.grid.FirstVisible(p)
		}
	}
	p.layout()
}

// hasGraph reports whether there is anything to render (vs. the empty state).
func (p *configPane) hasGraph() bool { return p.graph != nil && len(p.graph.Nodes) > 0 }

// Title is the tab label.
func (p *configPane) Title() string { return "Config" }

// SetSize fixes the render size.
func (p *configPane) SetSize(w, h int) { p.w, p.h = w, h; p.layout() }

// layout re-sizes the inner grid around the banner and search lines.
func (p *configPane) layout() {
	top := p.bannerLines()
	bottom := 0
	if p.searching || p.searchMsg != "" {
		bottom = 1
	}
	gh := p.h - top - bottom
	if gh < 1 {
		gh = 1
	}
	p.grid.SetSize(p.w, gh)
	p.editor.SetSize(p.w, p.h)
}

// bannerLines is 1 when parse diagnostics warrant the warning banner.
func (p *configPane) bannerLines() int {
	if p.graph != nil && len(p.graph.Diags) > 0 {
		return 1
	}
	return 0
}

// CapturingInput is true while the search input or edit overlay owns typing.
func (p *configPane) CapturingInput() bool { return p.searching || p.editor.open }

// Update routes one message.
func (p *configPane) Update(msg tea.Msg) (Pane, tea.Cmd) {
	if p.editor.open {
		return p, p.editor.update(msg, p.graph)
	}
	key, isKey := "", false
	if k, ok := msg.(tea.KeyMsg); ok {
		key, isKey = k.String(), true
	}
	if p.searching {
		return p, p.updateSearch(msg, key, isKey)
	}
	if !isKey || !p.hasGraph() {
		return p, nil
	}
	switch key {
	case "/":
		p.searching = true
		p.searchMsg = ""
		p.layout()
		return p, p.search.Focus()
	case " ", "space":
		p.toggleExpand()
		return p, nil
	case "x":
		p.expanded = map[string]bool{}
		return p, nil
	case "e":
		if n := configNodeOf(p.grid.Selected()); n != nil {
			p.editor.openFor(n)
			p.layout()
		}
		return p, nil
	}
	p.grid.Move(key, p)
	return p, nil
}

// updateSearch handles keys while the search input is focused.
func (p *configPane) updateSearch(msg tea.Msg, key string, isKey bool) tea.Cmd {
	if isKey {
		switch key {
		case "esc":
			p.searching = false
			p.search.Blur()
			p.search.SetValue("")
			p.searchMsg = ""
			p.layout()
			return nil
		case "enter":
			q := p.search.Value()
			p.searching = false
			p.search.Blur()
			if c, r, ok := p.grid.Grid.Search(q, p.grid.Col, p.grid.Row); ok {
				p.grid.Col, p.grid.Row = c, r
				p.grid.EnsureColVisible()
				p.searchMsg = ""
			} else {
				p.searchMsg = "no match for \"" + q + "\""
				// A failed search that names a slash command is almost always
				// someone typing /doctor with the pane focused: '/' opened this
				// search and swallowed the command. Point them at the chat box.
				if name := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(q), "/")); name != "" {
					if cmd, ok := assistant.Lookup(name); ok {
						p.searchMsg = "no match for \"" + q + "\" — for the /" + cmd.Name + " command, press : then type /" + cmd.Name
					}
				}
			}
			p.search.SetValue("")
			p.layout()
			return nil
		}
	}
	var cmd tea.Cmd
	p.search, cmd = p.search.Update(msg)
	return cmd
}

// toggleExpand flips the expansion of the selected card.
func (p *configPane) toggleExpand() {
	if n := configNodeOf(p.grid.Selected()); n != nil {
		p.expanded[n.Addr] = !p.expanded[n.Addr]
	}
}

// selectAddr moves the selection to a node by address (used after reloads).
func (p *configPane) selectAddr(addr string) bool { return p.grid.Select(addr, p) }

// View renders the pane at its size.
func (p *configPane) View() string {
	if p.editor.open {
		return p.editor.View()
	}
	if !p.hasGraph() {
		return centerBlock(p.emptyMessage(), p.h, p.w, p.styles.dim)
	}
	var lines []string
	if p.bannerLines() == 1 {
		lines = append(lines, p.bannerLine())
	}
	lines = append(lines, strings.Split(p.grid.View(p), "\n")...)
	if p.searching || p.searchMsg != "" {
		lines = append(lines, p.searchLine())
	}
	return padLines(lines, p.h, p.w)
}

// emptyMessage is shown when the directory has no .tf files.
func (p *configPane) emptyMessage() string {
	return "no .tf files in " + p.dir + " — create main.tf, or type a prompt below and let claude scaffold one"
}

// bannerLine is the dim parse-warning banner.
func (p *configPane) bannerLine() string {
	msg := fmt.Sprintf("%d parse warnings — see /doctor", len(p.graph.Diags))
	return padANSI(p.styles.dim.Render(clip(msg, p.w)), p.w)
}

// searchLine is the reserved bottom line: the live input, or the no-match hint.
func (p *configPane) searchLine() string {
	if p.searching {
		return padANSI(clipANSI(p.search.View(), p.w), p.w)
	}
	msg := p.styles.flashErr.Render(p.searchMsg) + p.styles.faint.Render("  (/ to search again)")
	return padANSI(clipANSI(msg, p.w), p.w)
}

// StatusLine summarizes the selected node for the shared status bar.
func (p *configPane) StatusLine() string {
	if !p.hasGraph() {
		if p.loadErr != nil {
			return p.styles.dim.Render(errShort(p.loadErr))
		}
		return p.styles.dim.Render("no configuration loaded")
	}
	n := configNodeOf(p.grid.Selected())
	if n == nil {
		return ""
	}
	head := p.styles.text.Render(configSymbol(n.Kind) + " " + n.Addr)
	meta := fmt.Sprintf("  %s  %s:%d  · %d deps / %d dependents",
		n.Kind, n.File, n.DefRange.Start.Line, len(n.DepsOut), len(n.DepsIn))
	return head + p.styles.dim.Render(meta)
}

// --- graphgrid.Delegate ------------------------------------------------------

// CardLines are the styled inner lines of a config card. The count depends only
// on expansion state (keyed by address), never on selection.
func (p *configPane) CardLines(n graphgrid.Node, selected bool, textW int) []string {
	node := configNodeOf(n)
	if node == nil {
		return []string{""}
	}
	head := lipgloss.NewStyle().Foreground(configColor(node.Kind)).
		Render(clip(configSymbol(node.Kind)+" "+node.Addr, textW))
	lines := []string{head}
	if p.expanded[node.Addr] {
		for _, a := range node.Attrs {
			lines = append(lines, p.styles.dim.Render(clip("  "+a.Name+" = "+oneLine(a.Expr), textW)))
		}
		for _, b := range node.Blocks {
			lines = append(lines, p.styles.faint.Render(clip("  "+b+" { }", textW)))
		}
	}
	return lines
}

// BorderColor is the card border hue.
func (p *configPane) BorderColor(n graphgrid.Node) lipgloss.TerminalColor {
	node := configNodeOf(n)
	if node == nil {
		return colFaint
	}
	return configColor(node.Kind)
}

// Visible: the Config pane shows every object (no filter).
func (p *configPane) Visible(n graphgrid.Node) bool { return true }

// ColumnTitle labels each layer with its node count.
func (p *configPane) ColumnTitle(col int) string {
	return fmt.Sprintf("Layer %d · %d", col, p.grid.Grid.ColLen(col))
}
