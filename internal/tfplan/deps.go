package tfplan

import (
	"encoding/json"
	"sort"
	"strings"
)

// This file derives block-level dependency edges from the plan JSON and wires
// them onto the graph as DepsOut/DepsIn.
//
// Strategy (mirrors Terraform's AttachDependenciesTransformer):
//  1. Prefer Terraform's fully-resolved depends_on from prior_state / planned_values
//     (carries cross-module edges that flow through locals/outputs).
//  2. Fall back to configuration references when the values trees have no edges.
//     The config walk handles cross-module deps two ways:
//     a. module.X.* references expand to the concrete resources inside module.X.
//     b. Resources inside a module inherit deps from the module call's input
//        expressions (e.g. subaccount=btp_subaccount.self.id propagates to all
//        resources in that module).

// hasEdges reports whether the dep map holds at least one actual edge.
func hasEdges(deps map[string]map[string]bool) bool {
	for _, set := range deps {
		if len(set) > 0 {
			return true
		}
	}
	return false
}

// collectStateDeps walks the plan's resolved values (prior_state or
// planned_values), recording each resource's depends_on.
func collectStateDeps(m rawValuesModule, out map[string]map[string]bool) {
	for _, r := range m.Resources {
		block := blockAddress(r.Address)
		set := out[block]
		if set == nil {
			set = map[string]bool{}
			out[block] = set
		}
		for _, dep := range r.DependsOn {
			if up := blockAddress(dep); up != block {
				set[up] = true
			}
		}
	}
	for _, c := range m.ChildModules {
		collectStateDeps(c, out)
	}
}

// collectModuleDeps walks a configuration module tree, recording for each
// resource block the set of resource blocks it depends on.
//
// prefix is the module address prefix (e.g. "module.foo." for child modules).
// inherited contains upstream resource blocks that every resource in this module
// inherits because the parent module call's input expressions referenced them.
func collectModuleDeps(m rawConfigModule, prefix string, inherited map[string]bool, out map[string]map[string]bool) {
	for _, r := range m.Resources {
		block := prefix + r.Address
		set := out[block]
		if set == nil {
			set = map[string]bool{}
			out[block] = set
		}
		// Propagate deps from the enclosing module call's inputs.
		for up := range inherited {
			if up != block {
				set[up] = true
			}
		}
		// Direct attribute references (expands module.X to concrete resources).
		for _, expr := range r.Expressions {
			for _, ref := range extractReferences(expr) {
				for _, addr := range refToAddresses(ref, prefix, m) {
					if addr != block {
						set[addr] = true
					}
				}
			}
		}
		// Explicit depends_on.
		for _, ref := range r.DependsOn {
			for _, addr := range refToAddresses(ref, prefix, m) {
				if addr != block {
					set[addr] = true
				}
			}
		}
	}

	// Recurse into child module calls.
	for name, call := range m.ModuleCalls {
		childPrefix := prefix + "module." + name + "."

		// Every resource inside the child inherits deps from the module call's
		// own input expressions (these reference resources in the current module).
		childInherited := map[string]bool{}
		for up := range inherited {
			childInherited[up] = true
		}
		for _, expr := range call.Expressions {
			for _, ref := range extractReferences(expr) {
				for _, addr := range refToAddresses(ref, prefix, m) {
					childInherited[addr] = true
				}
			}
		}

		collectModuleDeps(call.Module, childPrefix, childInherited, out)
	}
}

// extractReferences recursively pulls every string under any "references" array
// in an expression value (which may be a scalar, object, or nested block list).
func extractReferences(raw json.RawMessage) []string {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil
	}
	var refs []string
	var walk func(any)
	walk = func(node any) {
		switch t := node.(type) {
		case map[string]any:
			if r, ok := t["references"].([]any); ok {
				for _, e := range r {
					if s, ok := e.(string); ok {
						refs = append(refs, s)
					}
				}
			}
			for k, child := range t {
				if k == "references" {
					continue
				}
				walk(child)
			}
		case []any:
			for _, child := range t {
				walk(child)
			}
		}
	}
	walk(v)
	return refs
}

// refToAddresses maps a Terraform reference string to one or more resource block
// addresses. module.X references expand to the concrete resources inside that
// child module. Returns nil for non-resource references (var/local/etc.).
func refToAddresses(ref, prefix string, m rawConfigModule) []string {
	parts := strings.Split(ref, ".")
	if len(parts) < 2 {
		return nil
	}
	switch parts[0] {
	case "var", "local", "each", "count", "path", "terraform", "self":
		return nil
	case "module":
		modName := stripIndex(parts[1])
		call, ok := m.ModuleCalls[modName]
		if !ok {
			return nil
		}
		// Expand to all concrete resources in the child module.
		childPrefix := prefix + "module." + modName + "."
		var addrs []string
		for _, r := range call.Module.Resources {
			addrs = append(addrs, childPrefix+r.Address)
		}
		return addrs
	case "data":
		if len(parts) < 3 {
			return nil
		}
		return []string{prefix + "data." + stripIndex(parts[1]) + "." + stripIndex(parts[2])}
	default:
		return []string{prefix + stripIndex(parts[0]) + "." + stripIndex(parts[1])}
	}
}

func stripIndex(s string) string {
	if i := strings.IndexByte(s, '['); i >= 0 {
		return s[:i]
	}
	return s
}

// applyEdges wires DepsOut/DepsIn on nodes from the block->upstream map, keeping
// only edges whose endpoints both exist in the plan.
func (g *Graph) applyEdges(deps map[string]map[string]bool) {
	for block, set := range deps {
		node := g.ByBlock[block]
		if node == nil {
			continue
		}
		for up := range set {
			if g.ByBlock[up] == nil {
				continue
			}
			node.DepsOut = append(node.DepsOut, up)
			g.ByBlock[up].DepsIn = append(g.ByBlock[up].DepsIn, block)
		}
	}
	for _, n := range g.Nodes {
		sort.Strings(n.DepsOut)
		sort.Strings(n.DepsIn)
	}
}
