package tfplan

import (
	"sort"

	"github.com/omarismail/terraform-plan-tui/internal/dag"
)

// This file turns the wired dependency graph into a columnar layout: each node
// gets a layer (longest path from a root) and a deterministic row within it.

// assignLayers gives each node a layer = longest dependency path from a root,
// so resources with no dependencies sit in column 0 and dependents grow rightward.
func (g *Graph) assignLayers() {
	ids := make([]string, len(g.Nodes))
	for i, n := range g.Nodes {
		ids[i] = n.Block
	}
	layers := dag.Layers(ids, func(block string) []string {
		var deps []string
		for _, up := range g.ByBlock[block].DepsOut {
			if g.ByBlock[up] != nil { // references to blocks outside the plan
				deps = append(deps, up)
			}
		}
		return deps
	})
	for _, n := range g.Nodes {
		n.Layer = layers[n.Block]
	}
}

// buildLayers groups nodes into ordered columns.
func (g *Graph) buildLayers() {
	if len(g.Nodes) == 0 {
		g.Layers = nil
		return
	}
	maxLayer := 0
	for _, n := range g.Nodes {
		if n.Layer > maxLayer {
			maxLayer = n.Layer
		}
	}
	g.Layers = make([][]*Node, maxLayer+1)
	for _, n := range g.Nodes {
		g.Layers[n.Layer] = append(g.Layers[n.Layer], n)
	}
	for c := range g.Layers {
		sortNodesByAddress(g.Layers[c])
		for r, n := range g.Layers[c] {
			n.Row = r
		}
	}
}

// sortNodesByAddress gives a deterministic within-layer ordering.
func sortNodesByAddress(nodes []*Node) {
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Block < nodes[j].Block })
}
