package ui

import (
	"fmt"
	"strconv"

	"github.com/charmbracelet/lipgloss"
	"github.com/omarismail/terraform-plan-tui/internal/graphgrid"
	"github.com/omarismail/terraform-plan-tui/internal/tfplan"
)

// renderGraph sizes the shared graphgrid widget to the current body and lets
// it render the columnar dependency graph; only the empty state is drawn here.
func (m Model) renderGraph() string {
	bodyH := m.bodyHeight()
	if !m.anyVisible() {
		return centerMessage(m.emptyMessage(), bodyH, m.width)
	}
	// m is a value copy, so resizing the local grid picks up the current body
	// height (embedded search reserves a line) without mutating shared state.
	m.grid.SetSize(m.width, bodyH)
	return m.grid.View(m)
}

// --- graphgrid.Delegate -------------------------------------------------------

// CardLines implements graphgrid.Delegate with the plan card content.
func (m Model) CardLines(n graphgrid.Node, selected bool, textW int) []string {
	return m.cardContentLines(planNodeOf(n), selected, textW)
}

// BorderColor implements graphgrid.Delegate: cards keep their action color.
func (m Model) BorderColor(n graphgrid.Node) lipgloss.TerminalColor {
	return actionColor(planNodeOf(n).ActionAgg())
}

// Visible implements graphgrid.Delegate with the changes-only filter.
func (m Model) Visible(n graphgrid.Node) bool {
	return m.nodeVisible(planNodeOf(n))
}

// ColumnTitle implements graphgrid.Delegate: "Layer N · seen/total" (the /total
// suffix appears only when the filter hides part of the column).
func (m Model) ColumnTitle(col int) string {
	label := fmt.Sprintf("Layer %d", col)
	if n := len(m.visibleRows(col)); n != m.g.ColLen(col) {
		label += fmt.Sprintf(" · %d/%d", n, m.g.ColLen(col))
	} else {
		label += fmt.Sprintf(" · %d", n)
	}
	return label
}

// cardContentLines builds the inner (border-free) lines of a card. The line
// COUNT does not depend on `selected` (which only bolds the label), so it is
// safe to use for height measurement.
func (m Model) cardContentLines(n *tfplan.Node, selected bool, textW int) []string {
	act := n.ActionAgg()

	badge := ""
	if n.Count() > 1 {
		badge = " ×" + strconv.Itoa(n.Count())
	}
	avail := textW - 2 - len([]rune(badge))
	if avail < 1 {
		avail = 1
	}
	label := clip(n.Label(), avail)
	// Three-tier emphasis: selected = bright white; no-op = recedes; else normal.
	labelStyle := m.styles.text
	switch {
	case selected:
		labelStyle = lipgloss.NewStyle().Foreground(colSelText).Bold(true)
	case act == tfplan.ActionNoOp:
		labelStyle = m.styles.faint
	}
	sym := lipgloss.NewStyle().Foreground(actionColor(act)).Bold(true).Render(act.Symbol())
	lines := []string{sym + " " + labelStyle.Render(label) + m.styles.faint.Render(badge)}

	if m.expanded[n.Block] {
		idx := m.shownInstance(n)
		inst := n.Instances[idx]
		if n.Count() > 1 {
			info := fmt.Sprintf("instance %d/%d %s  [ ]", idx+1, n.Count(), inst.Action.Symbol())
			lines = append(lines, m.styles.faint.Render(clip(info, textW)))
		}
		diff := inst.Diff(m.showUnchanged)
		if len(diff) == 0 {
			lines = append(lines, m.styles.dim.Render("(no attribute changes)"))
		}
		for _, l := range diff {
			lines = append(lines, renderDiffLine(l, textW))
		}
	}
	return lines
}
