package ui

import (
	tea "github.com/charmbracelet/bubbletea"
)

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if m.embedded { // the host owns sizing (SetSize)
			return m, nil
		}
		m.width, m.height = msg.Width, msg.Height
		m.ready = true
		m.grid.SetSize(m.width, m.bodyHeight())
		return m, nil

	case tea.KeyMsg:
		if m.searching {
			return m.updateSearch(msg)
		}
		return m.updateKeys(msg)
	}
	return m, nil
}

func (m Model) updateSearch(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.searching = false
		m.search.Blur()
		m.search.SetValue("")
		return m, nil
	case "enter":
		q := m.search.Value()
		m.searching = false
		m.search.Blur()
		if c, r, ok := m.grid.Grid.Search(q, m.grid.Col, m.grid.Row); ok {
			m.mode = modeGraph
			m.grid.Col, m.grid.Row = c, r
			m.grid.SnapSelection(m)
			m.grid.EnsureColVisible()
			m.searchMsg = ""
		} else {
			m.searchMsg = "no match for \"" + q + "\""
		}
		m.search.SetValue("")
		return m, nil
	}
	var cmd tea.Cmd
	m.search, cmd = m.search.Update(msg)
	return m, cmd
}

func (m Model) updateKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		if m.embedded { // the host owns quit
			return m, nil
		}
		return m, tea.Quit

	case "esc":
		if m.showHelp {
			m.showHelp = false
		}
		if m.embedded {
			m.searchMsg = "" // frees the reserved search-message line
		}
		return m, nil

	case "?":
		if m.embedded { // the host owns help
			return m, nil
		}
		m.showHelp = !m.showHelp
		return m, nil

	case "/":
		m.searching = true
		m.searchMsg = ""
		m.search.Focus()
		return m, nil

	case "t":
		if m.mode == modeGraph {
			m.mode = modeList
			// align list selection with current graph node
			m.syncListToGraph()
		} else {
			m.mode = modeGraph
			m.syncGraphToList()
		}
		return m, nil

	case "u":
		m.showUnchanged = !m.showUnchanged
		return m, nil

	case "n":
		m.hideNoOp = !m.hideNoOp
		m.grid.SnapSelection(m)
		m.grid.EnsureColVisible()
		m.clampListSel()
		return m, nil

	case "x":
		// collapse everything
		m.expanded = map[string]bool{}
		return m, nil

	case " ", "space", "enter":
		m.toggleExpand()
		return m, nil

	case "[":
		m.cycleInstance(-1)
		return m, nil
	case "]":
		m.cycleInstance(1)
		return m, nil
	}

	if m.mode == modeList {
		return m.updateListNav(msg)
	}
	return m.updateGraphNav(msg)
}

// updateGraphNav delegates graph-mode movement to the shared grid widget.
func (m Model) updateGraphNav(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.grid.Move(msg.String(), m)
	return m, nil
}

// --- list navigation --------------------------------------------------------

func (m Model) updateListNav(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	n := len(m.listItems())
	switch msg.String() {
	case "up", "k":
		if m.listSel > 0 {
			m.listSel--
		}
	case "down", "j":
		if m.listSel < n-1 {
			m.listSel++
		}
	case "g", "home":
		m.listSel = 0
	case "G", "end":
		m.listSel = n - 1
	case "pgup":
		m.listSel -= 10
	case "pgdown":
		m.listSel += 10
	}
	if m.listSel < 0 {
		m.listSel = 0
	}
	if m.listSel > n-1 {
		m.listSel = n - 1
	}
	return m, nil
}

// --- shared actions ---------------------------------------------------------

func (m *Model) toggleExpand() {
	n := m.selectedNode()
	if n == nil {
		return
	}
	m.expanded[n.Block] = !m.expanded[n.Block]
}

func (m *Model) cycleInstance(delta int) {
	n := m.selectedNode()
	if n == nil || n.Count() <= 1 {
		return
	}
	idx := m.shownInstance(n) + delta
	if idx < 0 {
		idx = n.Count() - 1
	}
	if idx >= n.Count() {
		idx = 0
	}
	m.instanceIdx[n.Block] = idx
}

// clampListSel keeps the list-mode selection within the (possibly filtered) list.
func (m *Model) clampListSel() {
	n := len(m.listItems())
	if m.listSel >= n {
		m.listSel = n - 1
	}
	if m.listSel < 0 {
		m.listSel = 0
	}
}

// syncListToGraph / syncGraphToList keep the two modes pointing at the same node.
func (m *Model) syncListToGraph() {
	sel := planNodeOf(m.grid.Selected())
	if sel == nil {
		m.listSel = 0
		return
	}
	for i, n := range m.listItems() {
		if n.Block == sel.Block {
			m.listSel = i
			return
		}
	}
}

func (m *Model) syncGraphToList() {
	items := m.listItems()
	if m.listSel >= 0 && m.listSel < len(items) {
		if c, r, ok := m.g.Locate(items[m.listSel].Block); ok {
			m.grid.Col, m.grid.Row = c, r
			m.grid.EnsureColVisible()
		}
	}
}
