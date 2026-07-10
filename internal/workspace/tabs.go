package workspace

import (
	"strconv"
	"strings"
)

// The tab bar shows Config and State always, and Plan while a plan graph is
// loaded. The active tab is highlighted; the Plan tab carries its summary
// counts inline and a trailing "*" (via its Title) once stale.

// tabCount is the number of visible tabs.
func (m model) tabCount() int {
	if m.plan != nil {
		return 3
	}
	return 2
}

// paneAt returns the pane for tab index i.
func (m model) paneAt(i int) Pane {
	switch i {
	case 1:
		return m.state
	case 2:
		if m.plan != nil {
			return m.plan
		}
	}
	return m.config
}

// activePane is the pane for the current tab.
func (m model) activePane() Pane { return m.paneAt(m.active) }

// tabLabel is the text inside tab i, e.g. "1 Config" or "3 Plan* +2 ~1".
func (m model) tabLabel(i int) string {
	switch i {
	case 0:
		return "1 " + m.config.Title()
	case 1:
		return "2 " + m.state.Title()
	case 2:
		return "3 " + m.plan.Title() + m.planCounts()
	}
	return ""
}

// planCounts renders the plan's inline change summary (" +2 ~1 -1 ±1"),
// omitting zero categories.
func (m model) planCounts() string {
	s := m.plan.graph.Summary
	var parts []string
	if s.Add > 0 {
		parts = append(parts, "+"+strconv.Itoa(s.Add))
	}
	if s.Change > 0 {
		parts = append(parts, "~"+strconv.Itoa(s.Change))
	}
	if s.Destroy > 0 {
		parts = append(parts, "-"+strconv.Itoa(s.Destroy))
	}
	if s.Replace > 0 {
		parts = append(parts, "±"+strconv.Itoa(s.Replace))
	}
	if len(parts) == 0 {
		return ""
	}
	return " " + strings.Join(parts, " ")
}

// tabBarView renders the tab strip, padded to width.
func (m model) tabBarView() string {
	cells := make([]string, m.tabCount())
	for i := range cells {
		label := " " + m.tabLabel(i) + " "
		if i == m.active {
			cells[i] = m.styles.tabActive.Render(label)
		} else {
			cells[i] = m.styles.tabInactive.Render(label)
		}
	}
	return padANSI(clipANSI(strings.Join(cells, " "), m.width), m.width)
}
