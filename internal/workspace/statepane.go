package workspace

import (
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/omarismail/terraform-plan-tui/internal/graphgrid"
	"github.com/omarismail/terraform-plan-tui/internal/tfstate"
)

// The State pane renders `terraform show -json` state as a layered resource
// graph over graphgrid: expand a card to see one instance's attribute values,
// with [ and ] cycling between instances of a multi-instance block.

// stateNode adapts a *tfstate.Node to graphgrid.Node (ID = block address).
type stateNode struct{ n *tfstate.Node }

func (s stateNode) ID() string        { return s.n.Addr }
func (s stateNode) DepsOut() []string { return s.n.DepsOut }
func (s stateNode) DepsIn() []string  { return s.n.DepsIn }

// stateNodeOf unwraps the adapter (nil-safe).
func stateNodeOf(n graphgrid.Node) *tfstate.Node {
	if n == nil {
		return nil
	}
	return n.(stateNode).n
}

// newStateGrid mirrors a state's layers into a graphgrid.Grid.
func newStateGrid(st *tfstate.State) graphgrid.Grid {
	if st == nil {
		return graphgrid.Grid{}
	}
	cols := make([][]graphgrid.Node, len(st.Layers))
	for c, layer := range st.Layers {
		col := make([]graphgrid.Node, len(layer))
		for r, n := range layer {
			col[r] = stateNode{n}
		}
		cols[c] = col
	}
	return graphgrid.Grid{Columns: cols}
}

type statePane struct {
	state   *tfstate.State
	loadErr error

	grid        graphgrid.Model
	expanded    map[string]bool
	instanceIdx map[string]int

	w, h   int
	styles styles
}

// newStatePane builds an empty State pane (populated by setState).
func newStatePane(s styles) *statePane {
	return &statePane{
		styles:      s,
		expanded:    map[string]bool{},
		instanceIdx: map[string]int{},
	}
}

// setState swaps in freshly parsed state, preserving selection (by address) and
// expand state across refreshes. err records a `terraform show` failure.
func (p *statePane) setState(st *tfstate.State, err error) {
	prev := ""
	if n := stateNodeOf(p.grid.Selected()); n != nil {
		prev = n.Addr
	}
	p.state, p.loadErr = st, err
	p.grid = graphgrid.New(newStateGrid(st))
	if p.hasState() {
		if prev == "" || !p.grid.Select(prev, p) {
			p.grid.Col, p.grid.Row = p.grid.FirstVisible(p)
		}
	}
	p.layout()
}

// hasState reports whether there is a non-empty state to render.
func (p *statePane) hasState() bool {
	return p.state != nil && !p.state.Empty && len(p.state.Nodes) > 0
}

// Title is the tab label.
func (p *statePane) Title() string { return "State" }

// SetSize fixes the render size.
func (p *statePane) SetSize(w, h int) { p.w, p.h = w, h; p.layout() }

func (p *statePane) layout() { p.grid.SetSize(p.w, p.h) }

// CapturingInput: the State pane never owns raw typing.
func (p *statePane) CapturingInput() bool { return false }

// Update routes one message.
func (p *statePane) Update(msg tea.Msg) (Pane, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok || !p.hasState() {
		return p, nil
	}
	switch k.String() {
	case " ", "space":
		p.toggleExpand()
	case "[":
		p.cycleInstance(-1)
	case "]":
		p.cycleInstance(1)
	default:
		p.grid.Move(k.String(), p)
	}
	return p, nil
}

func (p *statePane) toggleExpand() {
	if n := stateNodeOf(p.grid.Selected()); n != nil {
		p.expanded[n.Addr] = !p.expanded[n.Addr]
	}
}

func (p *statePane) cycleInstance(delta int) {
	n := stateNodeOf(p.grid.Selected())
	if n == nil || len(n.Instances) <= 1 {
		return
	}
	idx := p.shownInstance(n) + delta
	if idx < 0 {
		idx = len(n.Instances) - 1
	}
	if idx >= len(n.Instances) {
		idx = 0
	}
	p.instanceIdx[n.Addr] = idx
}

// shownInstance is the currently displayed instance index for a block.
func (p *statePane) shownInstance(n *tfstate.Node) int {
	idx := p.instanceIdx[n.Addr]
	if idx < 0 || idx >= len(n.Instances) {
		return 0
	}
	return idx
}

// View renders the pane at its size.
func (p *statePane) View() string {
	if !p.hasState() {
		return centerBlock(p.emptyMessage(), p.h, p.w, p.styles.dim)
	}
	return p.grid.View(p)
}

// emptyMessage covers both the load-error and no-state states.
func (p *statePane) emptyMessage() string {
	if p.loadErr != nil {
		return errShort(p.loadErr) + "  (terraform init?)"
	}
	return "no state yet — press p then a to create infrastructure"
}

// StatusLine summarizes the selected resource, mirroring the Config pane.
func (p *statePane) StatusLine() string {
	if !p.hasState() {
		if p.loadErr != nil {
			return p.styles.dim.Render(errShort(p.loadErr))
		}
		return p.styles.dim.Render("no state")
	}
	n := stateNodeOf(p.grid.Selected())
	if n == nil {
		return ""
	}
	head := p.styles.text.Render(stateSymbol(n.Mode) + " " + n.Addr)
	meta := fmt.Sprintf("  %s  %d instance(s)  · %d deps / %d dependents",
		n.Mode, len(n.Instances), len(n.DepsOut), len(n.DepsIn))
	return head + p.styles.dim.Render(meta)
}

// --- graphgrid.Delegate ------------------------------------------------------

// CardLines are the styled inner lines of a state card: the address, and when
// expanded, one instance's values. Count depends only on expansion, not selection.
func (p *statePane) CardLines(n graphgrid.Node, selected bool, textW int) []string {
	node := stateNodeOf(n)
	if node == nil {
		return []string{""}
	}
	head := lipgloss.NewStyle().Foreground(stateColor(node.Mode)).
		Render(clip(stateSymbol(node.Mode)+" "+node.Addr, textW))
	lines := []string{head}
	if !p.expanded[node.Addr] {
		return lines
	}
	idx := p.shownInstance(node)
	inst := node.Instances[idx]
	label := fmt.Sprintf("  instance %d/%d", idx+1, len(node.Instances))
	if inst.Index != "" {
		label += " [" + inst.Index + "]"
	}
	lines = append(lines, p.styles.faint.Render(clip(label, textW)))
	for _, k := range sortedKeys(inst.Values) {
		row := "  " + k + " = " + formatValue(inst.Values[k])
		lines = append(lines, p.styles.dim.Render(clip(row, textW)))
	}
	return lines
}

// BorderColor is the card border hue.
func (p *statePane) BorderColor(n graphgrid.Node) lipgloss.TerminalColor {
	node := stateNodeOf(n)
	if node == nil {
		return colFaint
	}
	return stateColor(node.Mode)
}

// Visible: the State pane shows every resource (no filter).
func (p *statePane) Visible(n graphgrid.Node) bool { return true }

// ColumnTitle labels each layer with its node count.
func (p *statePane) ColumnTitle(col int) string {
	return fmt.Sprintf("Layer %d · %d", col, p.grid.Grid.ColLen(col))
}

// sortedKeys returns a map's keys in a stable order.
func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// valueFlattener makes control whitespace visible on one line: clip() cannot
// shorten an embedded newline, and a multi-line card row would break
// graphgrid's cardHeight invariant (cards below would be overdrawn).
var valueFlattener = strings.NewReplacer("\r\n", "⏎", "\n", "⏎", "\r", "⏎", "\t", " ")

// formatValue renders one attribute value on a single line; multi-line strings
// (user_data scripts, policy JSON) show their newlines as ⏎.
func formatValue(v any) string {
	switch t := v.(type) {
	case nil:
		return "null"
	case string:
		return valueFlattener.Replace(t)
	case bool:
		if t {
			return "true"
		}
		return "false"
	default:
		return valueFlattener.Replace(fmt.Sprintf("%v", t))
	}
}
