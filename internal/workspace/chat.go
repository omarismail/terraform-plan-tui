package workspace

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/omarismail/terraform-plan-tui/internal/assistant"
)

// The chat box is the single-line prompt docked at the very bottom. It is
// focused with ':' or 'i' and blurred with esc; enter submits and blurs. While
// focused the root routes every key here so a prompt can contain any character.
//
// Typing '/' opens a completion menu of the slash commands, rendered as an
// overlay directly above the chat line: up/down move the selection, tab
// completes the input without submitting, enter completes and submits, esc
// closes the menu (a second esc blurs). The menu tracks the input live — it
// filters by the prefix after '/' and disappears once arguments begin (first
// space) or the text no longer starts with '/'.

type chatModel struct {
	input   textinput.Model
	focused bool
	w       int

	menu    []assistant.SlashCommand // filtered matches; empty = menu closed
	menuSel int
}

// newChat builds the chat input with its placeholder.
func newChat() chatModel {
	ti := textinput.New()
	ti.Prompt = "> "
	ti.Placeholder = "prompt claude, or /command  (: to focus)"
	ti.PromptStyle = lipgloss.NewStyle().Foreground(colHeader)
	return chatModel{input: ti}
}

// setAgentHint retargets the placeholder at the selected coding agent.
func (c *chatModel) setAgentHint(agent string) {
	c.input.Placeholder = "prompt " + agent + ", or /command  (: to focus)"
}

// setWidth fits the input to the terminal width.
func (c *chatModel) setWidth(w int) {
	c.w = w
	if inner := w - len([]rune(c.input.Prompt)) - 1; inner > 1 {
		c.input.Width = inner
	}
}

// focus gives the input keyboard focus and returns its cursor-blink command.
func (c *chatModel) focus() tea.Cmd {
	c.focused = true
	return c.input.Focus()
}

// blur removes focus without submitting.
func (c *chatModel) blur() {
	c.focused = false
	c.input.Blur()
	c.closeMenu()
}

// value is the current input text.
func (c chatModel) value() string { return c.input.Value() }

// setValue replaces the input text.
func (c *chatModel) setValue(s string) { c.input.SetValue(s) }

// update forwards a message to the underlying textinput and re-derives the
// completion menu from the new text.
func (c chatModel) update(msg tea.Msg) (chatModel, tea.Cmd) {
	var cmd tea.Cmd
	c.input, cmd = c.input.Update(msg)
	c.refreshMenu()
	return c, cmd
}

// --- completion menu ---------------------------------------------------------

// menuOpen reports whether the completion menu is showing.
func (c chatModel) menuOpen() bool { return len(c.menu) > 0 }

// refreshMenu re-filters the slash commands against the current input: open
// while the text is a bare "/name" prefix (no arguments yet), closed otherwise.
// The selected command is kept when it survives the new filter.
func (c *chatModel) refreshMenu() {
	v := c.input.Value()
	if !strings.HasPrefix(v, "/") || strings.ContainsAny(v, " \t") {
		c.closeMenu()
		return
	}
	prefix := strings.ToLower(v[1:])
	var selName string
	if c.menuOpen() {
		selName = c.menu[c.menuSel].Name
	}
	c.menu = c.menu[:0]
	for _, cmd := range assistant.Commands() {
		if strings.HasPrefix(cmd.Name, prefix) {
			c.menu = append(c.menu, cmd)
		}
	}
	c.menuSel = 0
	for i, cmd := range c.menu {
		if cmd.Name == selName {
			c.menuSel = i
			break
		}
	}
}

// moveMenu moves the selection by delta, wrapping at both ends.
func (c *chatModel) moveMenu(delta int) {
	if n := len(c.menu); n > 0 {
		c.menuSel = ((c.menuSel+delta)%n + n) % n
	}
}

// acceptMenu completes the input to the selected command and closes the menu.
func (c *chatModel) acceptMenu() {
	if !c.menuOpen() {
		return
	}
	c.input.SetValue("/" + c.menu[c.menuSel].Name)
	c.input.CursorEnd()
	c.closeMenu()
}

// closeMenu hides the completion menu.
func (c *chatModel) closeMenu() { c.menu, c.menuSel = nil, 0 }

// menuView renders the dropdown rows (one per match, selected row marked),
// each clipped and padded to the chat width — the layout overlays them
// directly above the chat line.
func (c chatModel) menuView(s styles) []string {
	lines := make([]string, 0, len(c.menu))
	for i, cmd := range c.menu {
		name, summary := "/"+cmd.Name, cmd.Summary
		var row string
		if i == c.menuSel {
			row = s.menuSel.Render("▸ "+name) + "  " + s.text.Render(summary)
		} else {
			row = s.dim.Render("  "+name) + "  " + s.faint.Render(summary)
		}
		lines = append(lines, padANSI(clipANSI(row, c.w), c.w))
	}
	return lines
}

// View renders the chat line clipped and padded to width.
func (c chatModel) View() string {
	return padANSI(clipANSI(c.input.View(), c.w), c.w)
}
