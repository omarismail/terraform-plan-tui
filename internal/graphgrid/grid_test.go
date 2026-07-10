package graphgrid

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;?]*[a-zA-Z]")

func plain(s string) string { return ansiRe.ReplaceAllString(s, "") }

// stubNode is a minimal Node for tests.
type stubNode struct {
	id      string
	out, in []string
	lines   []string // extra inner lines beyond the id line
}

func (s *stubNode) ID() string        { return s.id }
func (s *stubNode) DepsOut() []string { return s.out }
func (s *stubNode) DepsIn() []string  { return s.in }

// stubDelegate renders one id line (plus any extra lines) per card and hides
// the ids in hidden.
type stubDelegate struct {
	hidden map[string]bool
}

func (d stubDelegate) CardLines(n Node, selected bool, textW int) []string {
	sn := n.(*stubNode)
	return append([]string{clip(sn.id, textW)}, sn.lines...)
}

func (d stubDelegate) BorderColor(n Node) lipgloss.TerminalColor {
	return lipgloss.Color("#3FB950")
}

func (d stubDelegate) Visible(n Node) bool { return !d.hidden[n.ID()] }

func (d stubDelegate) ColumnTitle(col int) string { return fmt.Sprintf("Layer %d", col) }

func hide(ids ...string) stubDelegate {
	d := stubDelegate{hidden: map[string]bool{}}
	for _, id := range ids {
		d.hidden[id] = true
	}
	return d
}

// testGrid is three layers with edges alpha->delta, bravo->echo,
// {delta,echo}->foxtrot (DepsOut points upstream/left).
func testGrid() Grid {
	alpha := &stubNode{id: "alpha", in: []string{"delta"}}
	bravo := &stubNode{id: "bravo", in: []string{"echo"}}
	charlie := &stubNode{id: "charlie"}
	delta := &stubNode{id: "delta", out: []string{"alpha"}, in: []string{"foxtrot"}}
	echo := &stubNode{id: "echo", out: []string{"bravo"}, in: []string{"foxtrot"}}
	foxtrot := &stubNode{id: "foxtrot", out: []string{"delta", "echo"}}
	return Grid{Columns: [][]Node{
		{alpha, bravo, charlie},
		{delta, echo},
		{foxtrot},
	}}
}

func TestGridAccessors(t *testing.T) {
	g := testGrid()
	if g.MaxCol() != 2 {
		t.Errorf("MaxCol = %d, want 2", g.MaxCol())
	}
	if (Grid{}).MaxCol() != -1 {
		t.Errorf("empty MaxCol = %d, want -1", (Grid{}).MaxCol())
	}
	if got := g.At(0, 1).ID(); got != "bravo" {
		t.Errorf("At(0,1) = %s, want bravo", got)
	}
	for _, bad := range [][2]int{{-1, 0}, {0, -1}, {3, 0}, {0, 3}, {1, 2}} {
		if g.At(bad[0], bad[1]) != nil {
			t.Errorf("At(%d,%d) should be nil", bad[0], bad[1])
		}
	}
	if g.ColLen(1) != 2 || g.ColLen(5) != 0 || g.ColLen(-1) != 0 {
		t.Errorf("ColLen wrong: %d %d %d", g.ColLen(1), g.ColLen(5), g.ColLen(-1))
	}
	if c, r, ok := g.Locate("foxtrot"); !ok || c != 2 || r != 0 {
		t.Errorf("Locate(foxtrot) = %d,%d,%v", c, r, ok)
	}
	if _, _, ok := g.Locate("nope"); ok {
		t.Errorf("Locate(nope) should fail")
	}
}

func TestSearch(t *testing.T) {
	g := testGrid()
	cases := []struct {
		name             string
		query            string
		fromCol, fromRow int
		wantCol, wantRow int
		wantOK           bool
	}{
		{"forward in column", "charlie", 0, 0, 0, 2, true},
		{"case-insensitive", "DELTA", 0, 0, 1, 0, true},
		{"wraps around", "alpha", 2, 0, 0, 0, true},
		{"skips self, finds next", "e", 0, 2, 1, 0, true}, // charlie itself excluded, delta has an e
		{"trimmed whitespace", "  echo  ", 0, 0, 1, 1, true},
		{"empty query", "", 0, 0, 0, 0, false},
		{"no match", "zzz", 0, 0, 0, 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			col, row, ok := g.Search(c.query, c.fromCol, c.fromRow)
			if ok != c.wantOK || (ok && (col != c.wantCol || row != c.wantRow)) {
				t.Errorf("Search(%q, %d, %d) = %d,%d,%v; want %d,%d,%v",
					c.query, c.fromCol, c.fromRow, col, row, ok, c.wantCol, c.wantRow, c.wantOK)
			}
		})
	}
}

func TestMoveVertical(t *testing.T) {
	d := stubDelegate{}
	m := New(testGrid())

	m.Move("down", d)
	if m.Row != 1 {
		t.Errorf("down: row = %d, want 1", m.Row)
	}
	m.Move("j", d)
	m.Move("down", d) // already at bottom, stays
	if m.Row != 2 {
		t.Errorf("down x2: row = %d, want 2", m.Row)
	}
	m.Move("up", d)
	if m.Row != 1 {
		t.Errorf("up: row = %d, want 1", m.Row)
	}
	m.Move("g", d)
	if m.Row != 0 {
		t.Errorf("g: row = %d, want 0", m.Row)
	}
	m.Move("G", d)
	if m.Row != 2 {
		t.Errorf("G: row = %d, want 2", m.Row)
	}
	m.Move("pgup", d)
	if m.Row != 0 {
		t.Errorf("pgup: row = %d, want 0", m.Row)
	}
	m.Move("pgdown", d)
	if m.Row != 2 {
		t.Errorf("pgdown clamps at bottom: row = %d, want 2", m.Row)
	}
}

func TestMoveSkipsHiddenRows(t *testing.T) {
	d := hide("bravo")
	m := New(testGrid())
	m.Move("down", d)
	if m.Row != 2 {
		t.Errorf("down over hidden row: row = %d, want 2 (charlie)", m.Row)
	}
	m.Move("up", d)
	if m.Row != 0 {
		t.Errorf("up over hidden row: row = %d, want 0 (alpha)", m.Row)
	}
}

func TestMoveFollowsEdges(t *testing.T) {
	d := stubDelegate{}
	m := New(testGrid())

	// right follows alpha's dependent edge to delta, then delta's to foxtrot.
	m.Move("right", d)
	if m.Col != 1 || m.Row != 0 {
		t.Fatalf("right: at %d,%d, want 1,0 (delta)", m.Col, m.Row)
	}
	m.Move("l", d)
	if m.Col != 2 || m.Row != 0 {
		t.Fatalf("right x2: at %d,%d, want 2,0 (foxtrot)", m.Col, m.Row)
	}
	// left from foxtrot lands on its first visible dependency (delta).
	m.Move("left", d)
	if m.Col != 1 || m.Row != 0 {
		t.Fatalf("left: at %d,%d, want 1,0 (delta)", m.Col, m.Row)
	}

	// right with no edge falls back to the nearest row.
	m = New(testGrid())
	m.Col, m.Row = 0, 2 // charlie, no dependents
	m.Move("right", d)
	if m.Col != 1 || m.Row != 1 {
		t.Errorf("right from charlie: at %d,%d, want 1,1 (echo, nearest row)", m.Col, m.Row)
	}
}

func TestMoveRightSkipsHiddenTarget(t *testing.T) {
	d := hide("echo")
	m := New(testGrid())
	m.Col, m.Row = 0, 1 // bravo; its dependent echo is hidden
	m.Move("right", d)
	if m.Col != 1 || m.Row != 0 {
		t.Errorf("right to hidden dependent: at %d,%d, want 1,0 (delta, nearest visible)", m.Col, m.Row)
	}
}

func TestMoveSkipsEmptyColumn(t *testing.T) {
	d := hide("delta", "echo")
	m := New(testGrid())
	m.Move("right", d) // column 1 fully hidden, jump to foxtrot
	if m.Col != 2 || m.Row != 0 {
		t.Errorf("right over empty column: at %d,%d, want 2,0", m.Col, m.Row)
	}
}

func TestSnapSelection(t *testing.T) {
	// Hidden node snaps to the nearest visible row in the same column.
	m := New(testGrid())
	m.Col, m.Row = 0, 1
	m.SnapSelection(hide("bravo"))
	if m.Col != 0 || m.Row != 0 {
		t.Errorf("row snap: at %d,%d, want 0,0", m.Col, m.Row)
	}

	// Fully hidden column snaps to the nearest visible column.
	m = New(testGrid())
	m.SnapSelection(hide("alpha", "bravo", "charlie"))
	if m.Col != 1 || m.Row != 0 {
		t.Errorf("column snap: at %d,%d, want 1,0", m.Col, m.Row)
	}

	// Visible selection is untouched.
	m = New(testGrid())
	m.Col, m.Row = 1, 1
	m.SnapSelection(stubDelegate{})
	if m.Col != 1 || m.Row != 1 {
		t.Errorf("visible selection moved to %d,%d", m.Col, m.Row)
	}
}

func TestSelect(t *testing.T) {
	d := stubDelegate{}
	m := New(testGrid())
	m.SetSize(ColumnStride, 20) // one visible column, so selecting scrolls

	if !m.Select("foxtrot", d) {
		t.Fatalf("Select(foxtrot) = false")
	}
	if m.Col != 2 || m.Row != 0 {
		t.Errorf("after Select: at %d,%d, want 2,0", m.Col, m.Row)
	}
	if m.ColScroll != 2 {
		t.Errorf("after Select: ColScroll = %d, want 2", m.ColScroll)
	}
	if m.Select("nope", d) {
		t.Errorf("Select(nope) = true")
	}
	if m.Col != 2 || m.Row != 0 {
		t.Errorf("failed Select moved the selection to %d,%d", m.Col, m.Row)
	}
	if got := m.Selected().ID(); got != "foxtrot" {
		t.Errorf("Selected = %s, want foxtrot", got)
	}
}

func TestVisibleColsAndEnsureColVisible(t *testing.T) {
	m := New(testGrid())
	for _, c := range []struct{ w, want int }{
		{0, 1},                // clamps up to one column
		{ColumnStride, 1},     //
		{2 * ColumnStride, 2}, //
		{9 * ColumnStride, 3}, // clamps down to MaxCol+1
	} {
		m.SetSize(c.w, 20)
		if got := m.VisibleCols(); got != c.want {
			t.Errorf("VisibleCols at w=%d: %d, want %d", c.w, got, c.want)
		}
	}

	m.SetSize(ColumnStride, 20)
	m.Col = 2
	m.EnsureColVisible()
	if m.ColScroll != 2 {
		t.Errorf("scroll right: ColScroll = %d, want 2", m.ColScroll)
	}
	m.Col = 0
	m.EnsureColVisible()
	if m.ColScroll != 0 {
		t.Errorf("scroll left: ColScroll = %d, want 0", m.ColScroll)
	}
}

func TestVisibilityQueries(t *testing.T) {
	m := New(testGrid())
	if !m.AnyVisible(stubDelegate{}) {
		t.Errorf("AnyVisible = false on a populated grid")
	}
	if m.AnyVisible(hide("alpha", "bravo", "charlie", "delta", "echo", "foxtrot")) {
		t.Errorf("AnyVisible = true with everything hidden")
	}
	if c, r := m.FirstVisible(hide("alpha", "bravo")); c != 0 || r != 2 {
		t.Errorf("FirstVisible = %d,%d, want 0,2 (charlie)", c, r)
	}
	if c, r := m.FirstVisible(hide("alpha", "bravo", "charlie")); c != 1 || r != 0 {
		t.Errorf("FirstVisible = %d,%d, want 1,0 (delta)", c, r)
	}
	if rows := m.VisibleRows(0, hide("bravo")); len(rows) != 2 || rows[0] != 0 || rows[1] != 2 {
		t.Errorf("VisibleRows = %v, want [0 2]", rows)
	}
}

func TestViewGeometry(t *testing.T) {
	d := stubDelegate{}
	m := New(testGrid())
	w, h := 2*ColumnStride, 12
	m.SetSize(w, h)

	v := plain(m.View(d))
	lines := strings.Split(v, "\n")
	if len(lines) != h {
		t.Fatalf("View has %d lines, want %d", len(lines), h)
	}
	for i, l := range lines {
		if lw := len([]rune(l)); lw != w {
			t.Errorf("line %d width = %d, want %d", i, lw, w)
		}
	}
	if !strings.Contains(lines[0], "Layer 0") || !strings.Contains(lines[0], "Layer 1") {
		t.Errorf("sticky title row missing column titles: %q", lines[0])
	}
	if strings.Contains(v, "Layer 2") {
		t.Errorf("scrolled-out column title rendered")
	}
	if !strings.Contains(v, "┏") {
		t.Errorf("selected card is not drawn with a thick border")
	}
	if !strings.Contains(v, "▶") {
		t.Errorf("selection with an adjacent dependent draws no arrow")
	}
	if !strings.Contains(v, "alpha") || !strings.Contains(v, "delta") {
		t.Errorf("cards missing from view:\n%s", v)
	}
}

func TestViewHidesFilteredCards(t *testing.T) {
	m := New(testGrid())
	m.SetSize(3*ColumnStride, 14)
	v := plain(m.View(hide("bravo")))
	if strings.Contains(v, "bravo") {
		t.Errorf("hidden card rendered:\n%s", v)
	}
	if !strings.Contains(v, "charlie") {
		t.Errorf("visible card missing:\n%s", v)
	}
}

func TestViewWindowsToSelection(t *testing.T) {
	col := make([]Node, 6)
	for i := range col {
		col[i] = &stubNode{id: fmt.Sprintf("node%c", 'A'+i)}
	}
	d := stubDelegate{}
	m := New(Grid{Columns: [][]Node{col}})
	m.SetSize(ColumnStride, 8) // 7 card lines for 6 cards x 3 lines

	m.Row = 5
	v := plain(m.View(d))
	if !strings.Contains(v, "nodeF") {
		t.Errorf("selected bottom card not scrolled into view:\n%s", v)
	}
	if strings.Contains(v, "nodeA") {
		t.Errorf("top card should be scrolled out:\n%s", v)
	}
	if got := len(strings.Split(v, "\n")); got != 8 {
		t.Errorf("View has %d lines, want 8", got)
	}
}

func TestViewEmptyGridDoesNotPanic(t *testing.T) {
	m := New(Grid{})
	m.SetSize(40, 5)
	v := m.View(stubDelegate{})
	if got := len(strings.Split(v, "\n")); got != 5 {
		t.Errorf("empty grid View has %d lines, want 5", got)
	}
}

func TestCardHeightTracksDelegateLines(t *testing.T) {
	tall := &stubNode{id: "tall", lines: []string{"one", "two"}}
	m := New(Grid{Columns: [][]Node{{tall}}})
	if got := m.cardHeight(tall, stubDelegate{}); got != 5 {
		t.Errorf("cardHeight = %d, want 5 (3 content lines + borders)", got)
	}
}

func TestViewSanitizesMultilineCardLines(t *testing.T) {
	// A delegate line with an embedded newline must still occupy exactly one
	// terminal row — otherwise the card renders taller than cardHeight measured
	// and the next card down overdraws it. (The ⏎ replacement is width-
	// preserving, so a line the delegate clipped to textW stays within it.)
	tall := &stubNode{id: "tall", lines: []string{"user_data = one\ntwo"}}
	after := &stubNode{id: "after"}
	d := stubDelegate{}
	m := New(Grid{Columns: [][]Node{{tall, after}}})
	m.SetSize(ColumnStride, 12)

	box := m.renderCardBox(tall, false, d)
	if got, want := len(strings.Split(box, "\n")), m.cardHeight(tall, d); got != want {
		t.Errorf("renderCardBox height = %d, want cardHeight %d", got, want)
	}

	v := plain(m.View(d))
	if got := len(strings.Split(v, "\n")); got != 12 {
		t.Fatalf("View has %d lines, want 12", got)
	}
	if !strings.Contains(v, "⏎") {
		t.Errorf("embedded newline not flattened to ⏎:\n%s", v)
	}
	// tall is selected (thick border); its bottom border survives only when the
	// card occupied exactly the rows cardHeight predicted.
	if !strings.Contains(v, "┛") {
		t.Errorf("selected card's bottom border clobbered by the card below:\n%s", v)
	}
	if !strings.Contains(v, "after") {
		t.Errorf("card below the multi-line card missing:\n%s", v)
	}
}

func TestGapConnector(t *testing.T) {
	lines := gapConnector(3, 5, []int{0}, []int{2, 4}, map[int]bool{2: true, 4: true})
	if len(lines) != 5 {
		t.Fatalf("gapConnector returned %d lines, want 5", len(lines))
	}
	want := []string{"─╮ ", " │ ", " ├▶", " │ ", " ╰▶"}
	for i, w := range want {
		if got := plain(lines[i]); got != w {
			t.Errorf("line %d = %q, want %q", i, got, w)
		}
	}
	if gapConnector(3, 5, nil, nil, nil) != nil {
		t.Errorf("gapConnector with no rows should return nil")
	}
}

func TestJunctionChar(t *testing.T) {
	cases := []struct {
		up, down, left, right bool
		want                  rune
	}{
		{true, true, true, true, '┼'},
		{true, true, false, true, '├'},
		{true, true, true, false, '┤'},
		{false, true, true, true, '┬'},
		{true, false, true, true, '┴'},
		{true, true, false, false, '│'},
		{false, true, false, true, '╭'},
		{false, true, true, false, '╮'},
		{true, false, false, true, '╰'},
		{true, false, true, false, '╯'},
		{true, false, false, false, '│'},
		{false, true, false, false, '│'},
		{false, false, false, false, '─'},
	}
	for _, c := range cases {
		if got := junctionChar(c.up, c.down, c.left, c.right); got != c.want {
			t.Errorf("junctionChar(%v,%v,%v,%v) = %q, want %q", c.up, c.down, c.left, c.right, got, c.want)
		}
	}
}
