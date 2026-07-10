package workspace

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/omarismail/terraform-plan-tui/internal/tfconfig"
)

// The edit overlay is a modal over the Config pane listing an object's
// attributes. Selecting one opens a single-line input prefilled with its
// current expression; enter validates and saves via tfconfig.SetAttribute
// (errors shown inline, the file left untouched), esc backs out one level.
// While open the overlay captures raw input so no keystroke fires a hotkey.

// editAttr is one editable attribute row: its name and current expression.
type editAttr struct {
	name string
	expr string
}

type editorModel struct {
	open    bool
	node    *tfconfig.Node
	attrs   []editAttr
	sel     int
	editing bool // the input is focused (vs. the attribute list)
	input   textinput.Model
	errMsg  string

	w, h   int
	styles styles
}

// newEditor builds the overlay's input.
func newEditor(s styles) editorModel {
	ti := textinput.New()
	ti.Prompt = ""
	return editorModel{styles: s, input: ti}
}

// openFor populates the overlay for a node. Variables always offer a `default`
// row, appended when the block does not already declare one.
func (e *editorModel) openFor(n *tfconfig.Node) {
	e.open, e.node, e.sel, e.editing, e.errMsg = true, n, 0, false, ""
	e.attrs = nil
	seen := map[string]bool{}
	for _, a := range n.Attrs {
		e.attrs = append(e.attrs, editAttr{name: a.Name, expr: a.Expr})
		seen[a.Name] = true
	}
	if n.Kind == tfconfig.KindVariable && !seen["default"] {
		e.attrs = append(e.attrs, editAttr{name: "default", expr: ""})
	}
}

// close dismisses the overlay entirely.
func (e *editorModel) close() {
	e.open, e.editing = false, false
	e.input.Blur()
	e.input.SetValue("")
}

// SetSize fixes the overlay size (the whole pane area).
func (e *editorModel) SetSize(w, h int) { e.w, e.h = w, h }

// update handles one message. g is the current config graph, needed to write
// edits back. On a successful save it returns a command carrying configEditedMsg.
func (e *editorModel) update(msg tea.Msg, g *tfconfig.Graph) tea.Cmd {
	key, isKey := "", false
	if k, ok := msg.(tea.KeyMsg); ok {
		key, isKey = k.String(), true
	}

	if e.editing {
		if isKey {
			switch key {
			case "esc":
				e.editing = false
				e.input.Blur()
				e.errMsg = ""
				return nil
			case "enter":
				return e.save(g)
			}
		}
		var cmd tea.Cmd
		e.input, cmd = e.input.Update(msg)
		return cmd
	}

	if !isKey {
		return nil
	}
	switch key {
	case "esc":
		e.close()
	case "up", "k":
		if e.sel > 0 {
			e.sel--
		}
	case "down", "j":
		if e.sel < len(e.attrs)-1 {
			e.sel++
		}
	case "enter":
		return e.startEditing()
	}
	return nil
}

// startEditing focuses the input, prefilled with the selected attribute's
// current expression (multi-line expressions collapsed to one line).
func (e *editorModel) startEditing() tea.Cmd {
	if e.sel < 0 || e.sel >= len(e.attrs) {
		return nil
	}
	e.editing = true
	e.errMsg = ""
	e.input.SetValue(oneLine(e.attrs[e.sel].expr))
	e.input.CursorEnd()
	return e.input.Focus()
}

// save validates and writes the edited expression. A validation or write error
// is shown inline and leaves both the file and the overlay untouched.
func (e *editorModel) save(g *tfconfig.Graph) tea.Cmd {
	a := e.attrs[e.sel]
	if err := tfconfig.SetAttribute(g, e.node.Addr, a.name, e.input.Value()); err != nil {
		e.errMsg = errShort(err)
		return nil
	}
	addr, attr := e.node.Addr, a.name
	e.close()
	return func() tea.Msg { return configEditedMsg{addr: addr, attr: attr} }
}

// View renders the overlay filling the pane area, windowing the attribute list
// around the selection so it stays visible (input included) when there are
// more rows than the height minus the header/hint/error rows can fit.
func (e editorModel) View() string {
	if e.node == nil {
		return padLines(nil, e.h, e.w)
	}
	lines := []string{e.styles.header.Render(clip("edit "+e.node.Addr, e.w)), ""}
	fixed := len(lines) + 2 // plus the blank + hint rows appended below
	if e.errMsg != "" {
		fixed += 2
	}
	start, end := attrWindow(len(e.attrs), e.sel, e.h-fixed)
	for i := start; i < end; i++ {
		a := e.attrs[i]
		marker := "  "
		if i == e.sel {
			marker = "▸ "
		}
		if i == e.sel && e.editing {
			lines = append(lines, clipANSI(marker+a.name+" = "+e.input.View(), e.w))
			continue
		}
		expr := oneLine(a.expr)
		if expr == "" {
			expr = "(unset)"
		}
		row := marker + a.name + " = " + expr
		if i == e.sel {
			row = e.styles.text.Render(clip(row, e.w))
		} else {
			row = e.styles.dim.Render(clip(row, e.w))
		}
		lines = append(lines, row)
	}
	if e.errMsg != "" {
		lines = append(lines, "", e.styles.flashErr.Render(clip(e.errMsg, e.w)))
	}
	lines = append(lines, "", e.styles.faint.Render(clip("↑↓ select · enter edit/save · esc back", e.w)))
	return padLines(lines, e.h, e.w)
}

// attrWindow picks the [start,end) run of the n attribute rows that fits the
// row budget with sel visible, preferring to center it.
func attrWindow(n, sel, budget int) (start, end int) {
	if budget < 1 {
		budget = 1
	}
	if n <= budget {
		return 0, n
	}
	start = sel - budget/2
	if start > n-budget {
		start = n - budget
	}
	if start < 0 {
		start = 0
	}
	return start, start + budget
}

// oneLine collapses a possibly multi-line expression to a single display line.
func oneLine(expr string) string {
	return strings.Join(strings.Fields(expr), " ")
}
