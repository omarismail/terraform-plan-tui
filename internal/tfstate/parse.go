package tfstate

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/omarismail/terraform-plan-tui/internal/dag"
)

// This file decodes `terraform show -json` current-state output and builds the
// layered resource graph: instances grouped into block nodes, depends_on wired
// as edges, layers assigned via internal/dag.

// rawState mirrors the top level of `terraform show -json` state output.
type rawState struct {
	FormatVersion    string     `json:"format_version"`
	TerraformVersion string     `json:"terraform_version"`
	Values           *rawValues `json:"values"`
}

type rawValues struct {
	RootModule rawModule `json:"root_module"`
}

// rawModule is values.root_module or one entry of a child_modules array.
type rawModule struct {
	Address      string        `json:"address"`
	Resources    []rawResource `json:"resources"`
	ChildModules []rawModule   `json:"child_modules"`
}

type rawResource struct {
	Address string         `json:"address"`
	Mode    string         `json:"mode"`
	Type    string         `json:"type"`
	Name    string         `json:"name"`
	Index   any            `json:"index"`
	Values  map[string]any `json:"values"`
	// any, not map: a wholly-sensitive resource can emit a non-object marker
	// and must not fail the whole document.
	SensitiveValues any      `json:"sensitive_values"`
	DependsOn       []string `json:"depends_on"`
}

// Parse decodes the output of `terraform show -json` run against current state.
// A stateless document (no values block, or no resources anywhere) yields
// State{Empty: true} — never an error, so `{}` and fresh directories parse.
func Parse(showJSON []byte) (*State, error) {
	var raw rawState
	if err := json.Unmarshal(showJSON, &raw); err != nil {
		return nil, fmt.Errorf("parse state json: %w", err)
	}

	s := &State{
		ByAddr:           map[string]*Node{},
		TerraformVersion: raw.TerraformVersion,
	}
	deps := map[string]map[string]bool{} // block -> set of upstream blocks
	if raw.Values != nil {
		s.collectModule(raw.Values.RootModule, deps)
	}
	if len(s.Nodes) == 0 {
		s.Empty = true
		return s, nil
	}

	s.applyEdges(deps)
	s.assignLayers()
	s.buildLayers()
	return s, nil
}

// collectModule groups the module's resource instances into block nodes
// (recursing into child modules) and records each block's depends_on targets.
func (s *State) collectModule(m rawModule, deps map[string]map[string]bool) {
	for i := range m.Resources {
		r := &m.Resources[i]
		instAddr := qualifyAddress(r.Address, m.Address)
		block := blockAddress(instAddr)

		node := s.ByAddr[block]
		if node == nil {
			node = &Node{
				Addr:   block,
				Mode:   r.Mode,
				Type:   r.Type,
				Name:   r.Name,
				Module: m.Address,
			}
			s.ByAddr[block] = node
			s.Nodes = append(s.Nodes, node)
		}
		node.Instances = append(node.Instances, &Instance{
			Addr:   instAddr,
			Index:  formatIndex(r.Index),
			Values: maskSensitive(r.Values, r.SensitiveValues),
		})

		set := deps[block]
		if set == nil {
			set = map[string]bool{}
			deps[block] = set
		}
		for _, d := range r.DependsOn {
			set[blockAddress(d)] = true
		}
	}
	for _, child := range m.ChildModules {
		s.collectModule(child, deps)
	}
}

// applyEdges wires DepsOut/DepsIn from the block->upstream map, keeping only
// edges whose target block exists in state and dropping self-references (an
// instance's depends_on can normalize to its own block).
func (s *State) applyEdges(deps map[string]map[string]bool) {
	for block, set := range deps {
		node := s.ByAddr[block]
		for up := range set {
			if up == block || s.ByAddr[up] == nil {
				continue
			}
			node.DepsOut = append(node.DepsOut, up)
			s.ByAddr[up].DepsIn = append(s.ByAddr[up].DepsIn, block)
		}
	}
	for _, n := range s.Nodes {
		sort.Strings(n.DepsOut)
		sort.Strings(n.DepsIn)
	}
}

// assignLayers gives each node a layer = longest dependency path from a root.
// ids are passed sorted by Addr: with dependency cycles dag.Layers' result
// depends on walk order, and the layout must not flap between refreshes.
func (s *State) assignLayers() {
	ids := make([]string, len(s.Nodes))
	for i, n := range s.Nodes {
		ids[i] = n.Addr
	}
	sort.Strings(ids)
	layers := dag.Layers(ids, func(addr string) []string {
		return s.ByAddr[addr].DepsOut // targets verified to exist by applyEdges
	})
	for _, n := range s.Nodes {
		n.Layer = layers[n.Addr]
	}
}

// buildLayers groups nodes into ordered columns, sorted by Addr top to bottom.
func (s *State) buildLayers() {
	if len(s.Nodes) == 0 {
		s.Layers = nil
		return
	}
	maxLayer := 0
	for _, n := range s.Nodes {
		if n.Layer > maxLayer {
			maxLayer = n.Layer
		}
	}
	s.Layers = make([][]*Node, maxLayer+1)
	for _, n := range s.Nodes {
		s.Layers[n.Layer] = append(s.Layers[n.Layer], n)
	}
	for c := range s.Layers {
		col := s.Layers[c]
		sort.Slice(col, func(i, j int) bool { return col[i].Addr < col[j].Addr })
		for r, n := range col {
			n.Row = r
		}
	}
}

// maskSensitive replaces values whose top-level key is marked true in
// sensitive_values with "(sensitive)". Terraform also nests markers for
// sensitive elements inside lists and maps; those are not recursed into —
// only top-level true marks are masked (the whole-attribute-sensitive case).
func maskSensitive(values map[string]any, sensitive any) map[string]any {
	marks, ok := sensitive.(map[string]any)
	if !ok || len(marks) == 0 || len(values) == 0 {
		return values
	}
	for key, mark := range marks {
		if b, _ := mark.(bool); !b {
			continue
		}
		if _, exists := values[key]; exists {
			values[key] = "(sensitive)"
		}
	}
	return values
}

// qualifyAddress returns the absolute address of a resource inside a module.
// terraform emits absolute addresses inside child_modules already; the module
// prefix is added only when missing so both shapes parse identically.
func qualifyAddress(addr, module string) string {
	if module == "" || strings.HasPrefix(addr, module+".") {
		return addr
	}
	return module + "." + addr
}

// formatIndex renders a resource "index" field (count number or for_each key).
func formatIndex(v any) string {
	switch t := v.(type) {
	case float64:
		return strconv.FormatInt(int64(t), 10)
	case string:
		return strconv.Quote(t)
	default:
		return ""
	}
}

// indexSuffixRe matches a well-formed trailing instance index: a count number
// or a quoted for_each key. Anchored so a '[' inside the key never splits the
// address early.
var indexSuffixRe = regexp.MustCompile(`\[(\d+|".*")\]$`)

// blockAddress strips a trailing instance index ("[0]", `["key"]`) from an
// address — the same instance-grouping rule as internal/tfplan.
func blockAddress(addr string) string {
	if loc := indexSuffixRe.FindStringIndex(addr); loc != nil {
		return addr[:loc[0]]
	}
	return addr
}
