package ui

import (
	"github.com/omarismail/terraform-plan-tui/internal/graphgrid"
	"github.com/omarismail/terraform-plan-tui/internal/tfplan"
)

// planNode adapts a *tfplan.Node to graphgrid.Node (ID = block address).
type planNode struct{ n *tfplan.Node }

func (p planNode) ID() string        { return p.n.Block }
func (p planNode) DepsOut() []string { return p.n.DepsOut }
func (p planNode) DepsIn() []string  { return p.n.DepsIn }

// planNodeOf unwraps the adapter (nil-safe).
func planNodeOf(n graphgrid.Node) *tfplan.Node {
	if n == nil {
		return nil
	}
	return n.(planNode).n
}

// newGrid mirrors the plan graph's layer layout into a graphgrid.Grid.
func newGrid(g *tfplan.Graph) graphgrid.Grid {
	cols := make([][]graphgrid.Node, len(g.Layers))
	for c, layer := range g.Layers {
		col := make([]graphgrid.Node, len(layer))
		for r, n := range layer {
			col[r] = planNode{n}
		}
		cols[c] = col
	}
	return graphgrid.Grid{Columns: cols}
}
