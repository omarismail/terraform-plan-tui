package graphgrid

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Layout constants for the columnar graph.
const (
	// CardInner is the lipgloss Width of a card box (content + padding).
	CardInner = 30
	// CardOuter adds the left and right border cells.
	CardOuter = CardInner + 2
	// ColumnGap is wide enough to route dependency arrows.
	ColumnGap = 3
	// ColumnStride is one column's total horizontal budget.
	ColumnStride = CardOuter + ColumnGap
)

var (
	// Selection fills the card interior dark while the border keeps the
	// delegate's color — the cursor reads by contrast, not by hue.
	colSelBg = lipgloss.Color("#161B22")

	// colTitle dims the sticky column-title row.
	colTitle = lipgloss.Color("#484F58")
)

// View lays out the grid as columns of cards under a sticky column-title row,
// windowed to the visible band, with just-in-time dependency arrows drawn
// beside the selection. It returns exactly the height set via SetSize, every
// line padded to the width. Callers render their own empty state when
// AnyVisible is false.
func (m Model) View(d Delegate) string {
	bodyH := m.h
	cardsH := bodyH - 1
	if cardsH < 1 {
		cardsH = 1
	}
	if len(m.Grid.Columns) == 0 { // callers draw their own empty state
		return padLines(nil, bodyH, m.w)
	}

	vc := m.VisibleCols()
	startCol := m.ColScroll
	endCol := startCol + vc
	if endCol > m.Grid.MaxCol()+1 {
		endCol = m.Grid.MaxCol() + 1
	}

	// Vertical scroll is driven by the focused column's selected card; the same
	// offset is applied to every column so connected nodes stay roughly aligned.
	lineScroll := m.graphLineScroll(cardsH, d)
	spaces := strings.Repeat(" ", ColumnGap)

	// Column header row (sticky).
	titleStyle := lipgloss.NewStyle().Foreground(colTitle)
	var headerCells []string
	for c := startCol; c < endCol; c++ {
		headerCells = append(headerCells, titleStyle.Render(centerPad(d.ColumnTitle(c), CardOuter)))
	}
	out := []string{strings.Join(headerCells, spaces)}

	// Each column rendered windowed: only cards intersecting the visible band.
	bufs := make([][]string, 0, endCol-startCol)
	for c := startCol; c < endCol; c++ {
		bufs = append(bufs, m.renderColumnWindow(c, lineScroll, cardsH, d))
	}

	// Just-in-time dependency arrows from the selected node into the gaps beside it.
	leftGap, rightGap := m.dependencyArrows(startCol, endCol, lineScroll, cardsH, d)
	selVis := m.Col - startCol

	for i := 0; i < cardsH; i++ {
		var sb strings.Builder
		for j, buf := range bufs {
			sb.WriteString(buf[i])
			if j == len(bufs)-1 {
				break
			}
			switch {
			case leftGap != nil && j == selVis-1:
				sb.WriteString(leftGap[i])
			case rightGap != nil && j == selVis:
				sb.WriteString(rightGap[i])
			default:
				sb.WriteString(spaces)
			}
		}
		out = append(out, sb.String())
	}
	return padLines(out, bodyH, m.w)
}

// columnCenters maps each visible row in a column to the screen-Y of its card's
// vertical center (within the cards area; may fall outside [0, cardsH)).
func (m Model) columnCenters(c, lineScroll int, d Delegate) map[int]int {
	centers := map[int]int{}
	y := 0
	for _, r := range m.VisibleRows(c, d) {
		h := m.cardHeight(m.Grid.At(c, r), d)
		centers[r] = y - lineScroll + h/2
		y += h
	}
	return centers
}

// dependencyArrows builds the connector strings for the gaps immediately left and
// right of the selected node: left = arrows from its dependencies (in col-1) into
// it, right = arrows from it out to its dependents (in col+1). Neighbours in
// non-adjacent columns or scrolled off-screen are not drawn.
func (m Model) dependencyArrows(startCol, endCol, lineScroll, cardsH int, d Delegate) (left, right []string) {
	sel := m.Grid.At(m.Col, m.Row)
	if sel == nil {
		return nil, nil
	}
	wantLeft := m.Col-1 >= startCol && len(sel.DepsOut()) > 0
	wantRight := m.Col+1 < endCol && len(sel.DepsIn()) > 0
	if !wantLeft && !wantRight {
		return nil, nil
	}
	yS, ok := m.columnCenters(m.Col, lineScroll, d)[m.Row]
	if !ok {
		return nil, nil
	}
	if yS < 0 {
		yS = 0
	}
	if yS >= cardsH {
		yS = cardsH - 1
	}

	if wantLeft {
		deps := setOf(sel.DepsOut())
		centers := m.columnCenters(m.Col-1, lineScroll, d)
		var rows []int
		for _, r := range m.VisibleRows(m.Col-1, d) {
			if deps[m.Grid.At(m.Col-1, r).ID()] {
				if y, ok := centers[r]; ok && y >= 0 && y < cardsH {
					rows = append(rows, y)
				}
			}
		}
		if len(rows) > 0 {
			left = gapConnector(ColumnGap, cardsH, rows, []int{yS}, map[int]bool{yS: true})
		}
	}
	if wantRight {
		dependents := setOf(sel.DepsIn())
		centers := m.columnCenters(m.Col+1, lineScroll, d)
		var rows []int
		arrow := map[int]bool{}
		for _, r := range m.VisibleRows(m.Col+1, d) {
			if dependents[m.Grid.At(m.Col+1, r).ID()] {
				if y, ok := centers[r]; ok && y >= 0 && y < cardsH {
					rows = append(rows, y)
					arrow[y] = true
				}
			}
		}
		if len(rows) > 0 {
			right = gapConnector(ColumnGap, cardsH, []int{yS}, rows, arrow)
		}
	}
	return left, right
}

// graphLineScroll computes the vertical line offset that keeps the selected
// card visible within the focused column.
func (m Model) graphLineScroll(cardsH int, d Delegate) int {
	vrows := m.VisibleRows(m.Col, d)
	vi := indexOf(vrows, m.Row)
	if vi < 0 {
		return 0
	}
	selStart, total := 0, 0
	var selH int
	for i, r := range vrows {
		h := m.cardHeight(m.Grid.At(m.Col, r), d)
		if i == vi {
			selStart = total
			selH = h
		}
		total += h
	}
	return scrollFor(selStart, selH, total, cardsH)
}

// renderColumnWindow returns exactly cardsH lines for one column, rendering only
// the cards whose vertical extent intersects [lineScroll, lineScroll+cardsH).
func (m Model) renderColumnWindow(c, lineScroll, cardsH int, d Delegate) []string {
	buf := make([]string, cardsH)
	blank := strings.Repeat(" ", CardOuter)
	for i := range buf {
		buf[i] = blank
	}
	y := 0
	for _, r := range m.VisibleRows(c, d) {
		n := m.Grid.At(c, r)
		h := m.cardHeight(n, d)
		if y+h <= lineScroll { // entirely above the window
			y += h
			continue
		}
		if y >= lineScroll+cardsH { // entirely below the window
			break
		}
		selected := c == m.Col && r == m.Row
		for j, line := range strings.Split(m.renderCardBox(n, selected, d), "\n") {
			if pos := y + j - lineScroll; pos >= 0 && pos < cardsH {
				buf[pos] = line
			}
		}
		y += h
	}
	return buf
}

// cardHeight is the rendered height of n's card, borders included. Safe to use
// for measurement because CardLines' count must not depend on selection.
func (m Model) cardHeight(n Node, d Delegate) int {
	return len(d.CardLines(n, false, CardInner-2)) + 2 // + top & bottom border
}

// cardLineSanitizer makes raw line breaks in a delegate line visible instead
// of letting them add terminal rows.
var cardLineSanitizer = strings.NewReplacer("\r\n", "⏎", "\n", "⏎", "\r", "⏎")

// sanitizeCardLines forces each delegate-provided card line onto exactly one
// terminal row. cardHeight counts lines without rendering them, so a line with
// an embedded newline would render taller than measured and corrupt windowing
// and arrow placement for every card below it — defense in depth against a
// Delegate that forgets to flatten multi-line content.
func sanitizeCardLines(lines []string) []string {
	for i, line := range lines {
		if strings.ContainsAny(line, "\r\n") {
			lines[i] = cardLineSanitizer.Replace(line)
		}
	}
	return lines
}

// renderCardBox wraps a card's delegate-styled lines in its border. The border
// keeps the delegate's color; selection is shown only by the thick border and
// dark interior fill — the boundary hue never changes as the cursor moves.
func (m Model) renderCardBox(n Node, selected bool, d Delegate) string {
	style := lipgloss.NewStyle().
		Width(CardInner).
		Padding(0, 1).
		BorderForeground(d.BorderColor(n))
	if selected {
		style = style.Border(lipgloss.ThickBorder()).Background(colSelBg)
	} else {
		style = style.Border(lipgloss.RoundedBorder())
	}
	return style.Render(strings.Join(sanitizeCardLines(d.CardLines(n, selected, CardInner-2)), "\n"))
}
