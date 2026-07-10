package tfconfig

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/omarismail/terraform-plan-tui/internal/dag"
)

// This file turns a directory of .tf files into the Graph: parse each file,
// collect nodes and their raw references, then wire edges and assign the
// columnar layout.

// Load parses every *.tf file directly in dir (not recursive, hidden files
// skipped) into a config graph. A parse error in one file must not abort the
// rest: diagnostics are collected on the graph and nodes are built from
// whatever parses. Returns an error only when dir is unreadable or contains
// no .tf files — callers render those states themselves.
func Load(dir string) (*Graph, error) {
	files, err := tfFileNames(dir)
	if err != nil {
		return nil, err
	}
	g := &Graph{Dir: dir, ByAddr: map[string]*Node{}, Files: files}
	refs := map[string]map[string]bool{} // addr -> raw referenced addresses
	for _, name := range files {
		src, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			g.Diags = append(g.Diags, &hcl.Diagnostic{
				Severity: hcl.DiagError,
				Summary:  "Unreadable file",
				Detail:   fmt.Sprintf("Skipping %s: %s.", name, err),
			})
			continue
		}
		file, diags := hclsyntax.ParseConfig(src, name, hcl.InitialPos)
		g.Diags = append(g.Diags, diags...)
		if file == nil {
			continue
		}
		body, ok := file.Body.(*hclsyntax.Body)
		if !ok || body == nil {
			continue
		}
		g.collectFile(body, src, name, refs)
	}
	g.applyEdges(refs)
	g.assignLayers()
	g.buildLayers()
	return g, nil
}

// tfFileNames lists the .tf files directly in dir, sorted, relative.
func tfFileNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read config dir: %w", err)
	}
	var files []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".tf") {
			continue
		}
		files = append(files, name)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no .tf files in %s", dir)
	}
	sort.Strings(files)
	return files, nil
}

// collectFile adds one node per graphable top-level block (one per definition
// for locals blocks). provider/terraform/moved/import/check and any other
// non-graphable block types are skipped.
func (g *Graph) collectFile(body *hclsyntax.Body, src []byte, file string, refs map[string]map[string]bool) {
	for _, block := range body.Blocks {
		switch block.Type {
		case "variable":
			g.addLabeledBlock(KindVariable, block, src, file, refs)
		case "output":
			g.addLabeledBlock(KindOutput, block, src, file, refs)
		case "module":
			g.addLabeledBlock(KindModule, block, src, file, refs)
		case "resource":
			g.addLabeledBlock(KindResource, block, src, file, refs)
		case "data":
			g.addLabeledBlock(KindData, block, src, file, refs)
		case "locals":
			g.addLocals(block, src, file, refs)
		}
	}
}

// addLabeledBlock adds a node for one variable/output/module/resource/data block.
func (g *Graph) addLabeledBlock(kind Kind, block *hclsyntax.Block, src []byte, file string, refs map[string]map[string]bool) {
	want := 1
	if kind == KindResource || kind == KindData {
		want = 2
	}
	if len(block.Labels) < want {
		rng := block.DefRange()
		g.Diags = append(g.Diags, &hcl.Diagnostic{
			Severity: hcl.DiagWarning,
			Summary:  fmt.Sprintf("Malformed %s block", block.Type),
			Detail:   fmt.Sprintf("A %s block needs %d label(s); skipping.", block.Type, want),
			Subject:  &rng,
		})
		return
	}
	n := &Node{
		Kind:     kind,
		File:     file,
		DefRange: block.DefRange(),
		Attrs:    bodyAttrs(block.Body, src),
	}
	switch kind {
	case KindVariable:
		n.Name = block.Labels[0]
		n.Addr = "var." + n.Name
	case KindOutput:
		n.Name = block.Labels[0]
		n.Addr = "output." + n.Name
	case KindModule:
		n.Name = block.Labels[0]
		n.Addr = "module." + n.Name
	case KindResource:
		n.Type, n.Name = block.Labels[0], block.Labels[1]
		n.Addr = n.Type + "." + n.Name
	case KindData:
		n.Type, n.Name = block.Labels[0], block.Labels[1]
		n.Addr = "data." + n.Type + "." + n.Name
	}
	for _, b := range block.Body.Blocks {
		n.Blocks = append(n.Blocks, b.Type)
	}
	g.addNode(n, bodyRefs(block.Body), refs)
}

// addLocals adds one node per definition in a locals block.
func (g *Graph) addLocals(block *hclsyntax.Block, src []byte, file string, refs map[string]map[string]bool) {
	for _, attr := range bodyAttrOrder(block.Body) {
		set := map[string]bool{}
		exprRefs(attr.Expr, set)
		g.addNode(&Node{
			Addr:     "local." + attr.Name,
			Kind:     KindLocal,
			Name:     attr.Name,
			File:     file,
			DefRange: attr.NameRange,
			Attrs:    []Attr{{Name: attr.Name, Expr: exprSource(attr.Expr, src), Range: attr.Expr.Range()}},
		}, set, refs)
	}
}

// addNode registers a node unless its address is already taken — duplicates
// keep the first definition and add a diagnostic. References are recorded only
// for kept nodes so a dropped duplicate cannot contribute edges.
func (g *Graph) addNode(n *Node, upstream map[string]bool, refs map[string]map[string]bool) {
	if first := g.ByAddr[n.Addr]; first != nil {
		rng := n.DefRange
		g.Diags = append(g.Diags, &hcl.Diagnostic{
			Severity: hcl.DiagWarning,
			Summary:  fmt.Sprintf("Duplicate address %s", n.Addr),
			Detail:   fmt.Sprintf("%s is already defined in %s; keeping the first definition.", n.Addr, first.File),
			Subject:  &rng,
		})
		return
	}
	g.ByAddr[n.Addr] = n
	g.Nodes = append(g.Nodes, n)
	refs[n.Addr] = upstream
}

// bodyAttrOrder returns a body's attributes ordered as written (the hclsyntax
// attribute map has no order of its own).
func bodyAttrOrder(body *hclsyntax.Body) []*hclsyntax.Attribute {
	attrs := make([]*hclsyntax.Attribute, 0, len(body.Attributes))
	for _, a := range body.Attributes {
		attrs = append(attrs, a)
	}
	sort.Slice(attrs, func(i, j int) bool {
		return attrs[i].SrcRange.Start.Byte < attrs[j].SrcRange.Start.Byte
	})
	return attrs
}

// bodyAttrs converts a body's attributes to display Attrs, ordered as written.
func bodyAttrs(body *hclsyntax.Body, src []byte) []Attr {
	ordered := bodyAttrOrder(body)
	attrs := make([]Attr, len(ordered))
	for i, a := range ordered {
		attrs[i] = Attr{Name: a.Name, Expr: exprSource(a.Expr, src), Range: a.Expr.Range()}
	}
	return attrs
}

// exprSource returns the exact source slice of an expression, so multi-line
// expressions keep their newlines.
func exprSource(expr hclsyntax.Expression, src []byte) string {
	rng := expr.Range()
	if rng.Start.Byte < 0 || rng.End.Byte > len(src) || rng.Start.Byte > rng.End.Byte {
		return ""
	}
	return string(src[rng.Start.Byte:rng.End.Byte])
}

// applyEdges filters each node's raw references down to addresses that exist
// in the graph (unknown references are dropped), removes self-references, and
// wires sorted, deduped DepsOut/DepsIn.
func (g *Graph) applyEdges(refs map[string]map[string]bool) {
	for addr, set := range refs {
		node := g.ByAddr[addr]
		for up := range set {
			if up == addr || g.ByAddr[up] == nil {
				continue
			}
			node.DepsOut = append(node.DepsOut, up)
			g.ByAddr[up].DepsIn = append(g.ByAddr[up].DepsIn, addr)
		}
	}
	for _, n := range g.Nodes {
		sort.Strings(n.DepsOut)
		sort.Strings(n.DepsIn)
	}
}

// assignLayers gives each node a layer = longest dependency path from a root.
// ids are passed to dag.Layers sorted by address so the layout is
// deterministic across reloads even when the config has reference cycles.
func (g *Graph) assignLayers() {
	ids := make([]string, len(g.Nodes))
	for i, n := range g.Nodes {
		ids[i] = n.Addr
	}
	sort.Strings(ids)
	layers := dag.Layers(ids, func(addr string) []string { return g.ByAddr[addr].DepsOut })
	for _, n := range g.Nodes {
		n.Layer = layers[n.Addr]
	}
}

// buildLayers groups nodes into ordered columns, sorted by address.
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
		sort.Slice(g.Layers[c], func(i, j int) bool { return g.Layers[c][i].Addr < g.Layers[c][j].Addr })
		for r, n := range g.Layers[c] {
			n.Row = r
		}
	}
}
