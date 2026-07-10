// Package tfstate parses the JSON output of `terraform show -json` run against
// current state into a navigable domain model: a block-level resource graph
// laid out in dependency layers, with per-instance attribute values.
package tfstate

// Instance is one resource instance in state with its attribute values.
type Instance struct {
	Addr  string // full instance address, e.g. module.net.aws_instance.web[0]
	Index string // "", "0", or "\"key\""
	// Values are the instance's attribute values. Top-level keys marked true
	// in sensitive_values are masked to "(sensitive)" at parse time; nested
	// sensitivity markers (inside lists/maps) are not recursed into.
	Values map[string]any
}

// Node is a resource block: one or more instances that share a config block and
// therefore a position in the dependency graph.
type Node struct {
	Addr   string // block address without index; module-prefixed when nested
	Mode   string // "managed" | "data"
	Type   string
	Name   string
	Module string // module address, "" for root

	Instances []*Instance

	DepsOut []string // block addresses this node depends on (upstream)
	DepsIn  []string // block addresses that depend on this node (downstream)

	Layer int // column: 0 = no dependencies, grows rightward
	Row   int // position within the layer
}

// State is the whole parsed state.
type State struct {
	Nodes  []*Node
	ByAddr map[string]*Node
	Layers [][]*Node // Layers[c] = column c, ordered top to bottom

	TerraformVersion string
	Empty            bool // no resources in state
}

// At returns the node at (col, row), or nil if out of range.
func (s *State) At(col, row int) *Node {
	if col < 0 || col >= len(s.Layers) {
		return nil
	}
	column := s.Layers[col]
	if row < 0 || row >= len(column) {
		return nil
	}
	return column[row]
}

// ColLen returns the number of nodes in a column.
func (s *State) ColLen(col int) int {
	if col < 0 || col >= len(s.Layers) {
		return 0
	}
	return len(s.Layers[col])
}

// MaxLayer returns the index of the rightmost column (or -1 if empty).
func (s *State) MaxLayer() int { return len(s.Layers) - 1 }

// Locate returns the column/row of a node by block address.
func (s *State) Locate(addr string) (col, row int, ok bool) {
	n := s.ByAddr[addr]
	if n == nil {
		return 0, 0, false
	}
	return n.Layer, n.Row, true
}

// TotalInstances is the number of resource instances in state.
func (s *State) TotalInstances() int {
	n := 0
	for _, node := range s.Nodes {
		n += len(node.Instances)
	}
	return n
}
