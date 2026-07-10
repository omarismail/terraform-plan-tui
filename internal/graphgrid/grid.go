// Package graphgrid is a reusable columnar card-graph widget: it lays a
// layered dependency graph out as columns of bordered cards and handles the
// navigation between them. Geometry and key handling live here; per-node
// appearance and filtering come from a Delegate supplied by the caller on
// every call (never stored), so Bubble Tea value-copies stay safe.
package graphgrid

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Node is one card in the layered grid.
type Node interface {
	// ID is the node's unique address; Search and Select key on it.
	ID() string
	// DepsOut lists upstream neighbor IDs (drawn to the left).
	DepsOut() []string
	// DepsIn lists downstream neighbor IDs (drawn to the right).
	DepsIn() []string
}

// Grid is the layered layout. Columns[c] is column c, top to bottom.
type Grid struct{ Columns [][]Node }

// At returns the node at (col, row), or nil if out of range.
func (g Grid) At(col, row int) Node {
	if col < 0 || col >= len(g.Columns) {
		return nil
	}
	column := g.Columns[col]
	if row < 0 || row >= len(column) {
		return nil
	}
	return column[row]
}

// ColLen returns the number of nodes in a column.
func (g Grid) ColLen(col int) int {
	if col < 0 || col >= len(g.Columns) {
		return 0
	}
	return len(g.Columns[col])
}

// MaxCol returns the index of the rightmost column (or -1 if empty).
func (g Grid) MaxCol() int { return len(g.Columns) - 1 }

// Locate returns the column/row of a node by ID.
func (g Grid) Locate(id string) (col, row int, ok bool) {
	for c := range g.Columns {
		for r := range g.Columns[c] {
			if g.Columns[c][r].ID() == id {
				return c, r, true
			}
		}
	}
	return 0, 0, false
}

// Search finds the next node at or after (fromCol, fromRow) whose ID contains
// query (case-insensitive), scanning column-major with wraparound. Returns
// ok=false if none match.
func (g Grid) Search(query string, fromCol, fromRow int) (col, row int, ok bool) {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return 0, 0, false
	}
	// Build a flat, column-major ordering and search forward with wraparound.
	type pos struct{ c, r int }
	var order []pos
	for c := range g.Columns {
		for r := range g.Columns[c] {
			order = append(order, pos{c, r})
		}
	}
	start := 0
	for i, p := range order {
		if p.c == fromCol && p.r == fromRow {
			start = i + 1
			break
		}
	}
	for i := 0; i < len(order); i++ {
		p := order[(start+i)%len(order)]
		if strings.Contains(strings.ToLower(g.Columns[p.c][p.r].ID()), query) {
			return p.c, p.r, true
		}
	}
	return 0, 0, false
}

// Delegate supplies per-pane appearance and filtering. It is passed as an
// argument to every method that needs it (never stored) so Bubble Tea
// value-copies stay safe.
type Delegate interface {
	// CardLines are the styled inner lines of a card at textW columns. The
	// line COUNT must not depend on selected (used for height measurement).
	CardLines(n Node, selected bool, textW int) []string
	// BorderColor is the card's border hue; it does not change with selection.
	BorderColor(n Node) lipgloss.TerminalColor
	// Visible reports whether n passes the caller's filter.
	Visible(n Node) bool
	// ColumnTitle is the sticky header above column col, e.g. "Layer 0 · 3".
	ColumnTitle(col int) string
}

// Model is the navigation + viewport state over one Grid. Value semantics:
// pointer methods mutate, everything else copies freely.
type Model struct {
	Grid Grid

	// Col, Row is the selection; ColScroll the first on-screen column.
	Col, Row  int
	ColScroll int

	w, h int // set via SetSize; h includes the sticky column-title row
}

// New builds a model over g with the selection at the origin; callers position
// it with FirstVisible or Select.
func New(g Grid) Model { return Model{Grid: g} }

// SetSize tells the model how many terminal cells View may fill. h includes
// the sticky column-title row.
func (m *Model) SetSize(w, h int) {
	m.w, m.h = w, h
	m.EnsureColVisible()
}

// VisibleCols is width/ColumnStride clamped to [1, MaxCol()+1] — exported
// because callers' scroll indicators ("layers 2–4 of 7") need it.
func (m Model) VisibleCols() int {
	n := m.w / ColumnStride
	if n < 1 {
		n = 1
	}
	if n > m.Grid.MaxCol()+1 {
		n = m.Grid.MaxCol() + 1
	}
	return n
}

// Selected returns the node under the cursor, or nil when the selection is
// out of range.
func (m Model) Selected() Node { return m.Grid.At(m.Col, m.Row) }

// VisibleRows returns the row indices in col that pass the delegate's filter.
func (m Model) VisibleRows(col int, d Delegate) []int {
	var rows []int
	for r := 0; r < m.Grid.ColLen(col); r++ {
		if d.Visible(m.Grid.At(col, r)) {
			rows = append(rows, r)
		}
	}
	return rows
}

// AnyVisible reports whether any node passes the delegate's filter.
func (m Model) AnyVisible(d Delegate) bool {
	for c := 0; c <= m.Grid.MaxCol(); c++ {
		if len(m.VisibleRows(c, d)) > 0 {
			return true
		}
	}
	return false
}

// FirstVisible returns the first column/row holding a visible node, walking
// columns left to right ((0, 0) when nothing is visible).
func (m Model) FirstVisible(d Delegate) (col, row int) {
	for c := 0; c <= m.Grid.MaxCol(); c++ {
		if rows := m.VisibleRows(c, d); len(rows) > 0 {
			return c, rows[0]
		}
	}
	return 0, 0
}

// Select moves the selection to the node with the given ID and scrolls it into
// view; a target hidden by the filter snaps to the nearest visible node.
// Returns false, leaving the model untouched, when no node has that ID.
func (m *Model) Select(id string, d Delegate) bool {
	c, r, ok := m.Grid.Locate(id)
	if !ok {
		return false
	}
	m.Col, m.Row = c, r
	m.SnapSelection(d)
	m.EnsureColVisible()
	return true
}

// SnapSelection makes sure the selection points at a visible node: nearest
// visible row in the current column first, then the nearest visible column.
func (m *Model) SnapSelection(d Delegate) {
	if n := m.Grid.At(m.Col, m.Row); n != nil && d.Visible(n) {
		return
	}
	if rows := m.VisibleRows(m.Col, d); len(rows) > 0 {
		m.Row = nearestRow(rows, m.Row)
		return
	}
	// current column empty; find nearest visible column.
	for dist := 1; dist <= m.Grid.MaxCol()+1; dist++ {
		for _, c := range []int{m.Col - dist, m.Col + dist} {
			if c < 0 || c > m.Grid.MaxCol() {
				continue
			}
			if rows := m.VisibleRows(c, d); len(rows) > 0 {
				m.Col, m.Row = c, rows[0]
				return
			}
		}
	}
	m.Col, m.Row = m.FirstVisible(d)
}

// EnsureColVisible scrolls the column window so the selected column is on
// screen, and never further right than needed to show the last column — a
// scroll offset set while the model was narrower (or before SetSize, as when a
// pane restores its selection into a freshly built grid) must not strand empty
// space on the right once there is room.
func (m *Model) EnsureColVisible() {
	vc := m.VisibleCols()
	if max := m.Grid.MaxCol() + 1 - vc; m.ColScroll > max {
		m.ColScroll = max
	}
	if m.Col < m.ColScroll {
		m.ColScroll = m.Col
	}
	if m.Col > m.ColScroll+vc-1 {
		m.ColScroll = m.Col - vc + 1
	}
	if m.ColScroll < 0 {
		m.ColScroll = 0
	}
}

// Move handles one navigation key: up/k, down/j, left/h, right/l (left/right
// follow dependency edges), g/home = first visible row of the current column,
// G/end = last, pgup/pgdown = 5 repeated up/down selection steps. Any other
// key is ignored.
func (m *Model) Move(key string, d Delegate) {
	switch key {
	case "up", "k":
		m.moveUp(d)
	case "down", "j":
		m.moveDown(d)
	case "left", "h":
		m.moveLeft(d)
	case "right", "l":
		m.moveRight(d)
	case "g", "home":
		if rows := m.VisibleRows(m.Col, d); len(rows) > 0 {
			m.Row = rows[0]
		}
	case "G", "end":
		if rows := m.VisibleRows(m.Col, d); len(rows) > 0 {
			m.Row = rows[len(rows)-1]
		}
	case "pgup":
		for i := 0; i < 5; i++ {
			m.moveUp(d)
		}
	case "pgdown":
		for i := 0; i < 5; i++ {
			m.moveDown(d)
		}
	}
}

func (m *Model) moveUp(d Delegate) {
	rows := m.VisibleRows(m.Col, d)
	i := indexOf(rows, m.Row)
	if i > 0 {
		m.Row = rows[i-1]
	}
}

func (m *Model) moveDown(d Delegate) {
	rows := m.VisibleRows(m.Col, d)
	i := indexOf(rows, m.Row)
	if i >= 0 && i < len(rows)-1 {
		m.Row = rows[i+1]
	}
}

// moveLeft jumps to the nearest column leftward with a visible node, landing
// on a dependency of the current node when one is visible there.
func (m *Model) moveLeft(d Delegate) {
	cur := m.Grid.At(m.Col, m.Row)
	if cur == nil {
		return
	}
	deps := setOf(cur.DepsOut())
	for c := m.Col - 1; c >= 0; c-- {
		rows := m.VisibleRows(c, d)
		if len(rows) == 0 {
			continue
		}
		target := -1
		for _, r := range rows {
			if deps[m.Grid.At(c, r).ID()] {
				target = r
				break
			}
		}
		if target < 0 {
			target = nearestRow(rows, m.Row)
		}
		m.Col, m.Row = c, target
		m.EnsureColVisible()
		return
	}
}

// moveRight mirrors moveLeft toward dependents.
func (m *Model) moveRight(d Delegate) {
	cur := m.Grid.At(m.Col, m.Row)
	if cur == nil {
		return
	}
	dependents := setOf(cur.DepsIn())
	for c := m.Col + 1; c <= m.Grid.MaxCol(); c++ {
		rows := m.VisibleRows(c, d)
		if len(rows) == 0 {
			continue
		}
		target := -1
		for _, r := range rows {
			if dependents[m.Grid.At(c, r).ID()] {
				target = r
				break
			}
		}
		if target < 0 {
			target = nearestRow(rows, m.Row)
		}
		m.Col, m.Row = c, target
		m.EnsureColVisible()
		return
	}
}

// --- small slice/set helpers --------------------------------------------------

func indexOf(rows []int, v int) int {
	for i, r := range rows {
		if r == v {
			return i
		}
	}
	return -1
}

func nearestRow(rows []int, want int) int {
	best := rows[0]
	bestDist := abs(rows[0] - want)
	for _, r := range rows[1:] {
		if d := abs(r - want); d < bestDist {
			best, bestDist = r, d
		}
	}
	return best
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// setOf builds a lookup set from a slice of IDs.
func setOf(items []string) map[string]bool {
	s := make(map[string]bool, len(items))
	for _, it := range items {
		s[it] = true
	}
	return s
}
