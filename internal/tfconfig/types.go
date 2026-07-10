// Package tfconfig parses the *.tf files of a Terraform directory into a
// layered dependency graph — variables, locals, data sources, resources,
// modules, outputs — and writes attribute edits back into the source files
// with hclwrite, preserving formatting and comments.
package tfconfig

import "github.com/hashicorp/hcl/v2"

// Kind classifies a config node by the block construct that defines it.
type Kind string

const (
	KindVariable Kind = "variable" // addr var.<name>
	KindLocal    Kind = "local"    // addr local.<name>
	KindResource Kind = "resource" // addr <type>.<name>
	KindData     Kind = "data"     // addr data.<type>.<name>
	KindModule   Kind = "module"   // addr module.<name>
	KindOutput   Kind = "output"   // addr output.<name>
)

// Attr is one attribute as written: name plus the exact source text of its
// expression and its file range. Range is display-only — editing never uses
// stored offsets (the file may have changed since Load).
type Attr struct {
	Name  string
	Expr  string // raw source slice of the expression; multi-line exprs keep their newlines
	Range hcl.Range
}

// Node is one addressable config object: a block, or a single locals definition.
type Node struct {
	Addr     string
	Kind     Kind
	Type     string // resource/data type ("" otherwise)
	Name     string
	File     string // path relative to Graph.Dir
	DefRange hcl.Range

	Attrs  []Attr   // ordered as written; for locals: the single name=expr definition
	Blocks []string // names of nested blocks (lifecycle, ingress, ...), for display

	DepsOut []string // upstream addresses this node references; sorted, deduped, self-refs removed
	DepsIn  []string // downstream addresses that reference this node; sorted, deduped

	Layer int // column: 0 = no dependencies, grows rightward
	Row   int // position within the layer
}

// Graph is a parsed Terraform directory.
type Graph struct {
	Dir    string
	Nodes  []*Node
	ByAddr map[string]*Node
	Layers [][]*Node // Layers[c] = column c, ordered top to bottom

	Files []string        // .tf files parsed, sorted, relative to Dir
	Diags hcl.Diagnostics // non-fatal parse diagnostics
}

// At returns the node at (col, row), or nil if out of range.
func (g *Graph) At(col, row int) *Node {
	if col < 0 || col >= len(g.Layers) {
		return nil
	}
	column := g.Layers[col]
	if row < 0 || row >= len(column) {
		return nil
	}
	return column[row]
}

// ColLen returns the number of nodes in a column.
func (g *Graph) ColLen(col int) int {
	if col < 0 || col >= len(g.Layers) {
		return 0
	}
	return len(g.Layers[col])
}

// MaxLayer returns the index of the rightmost column (or -1 if empty).
func (g *Graph) MaxLayer() int { return len(g.Layers) - 1 }

// Locate returns the column/row of a node by address.
func (g *Graph) Locate(addr string) (col, row int, ok bool) {
	n := g.ByAddr[addr]
	if n == nil {
		return 0, 0, false
	}
	return n.Layer, n.Row, true
}

// ResourceCount is the number of managed resource nodes.
func (g *Graph) ResourceCount() int {
	n := 0
	for _, node := range g.Nodes {
		if node.Kind == KindResource {
			n++
		}
	}
	return n
}

// KindCounts tallies nodes by kind.
func (g *Graph) KindCounts() map[Kind]int {
	counts := map[Kind]int{}
	for _, node := range g.Nodes {
		counts[node.Kind]++
	}
	return counts
}
