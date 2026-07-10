package tfconfig

import (
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// This file maps expressions to the graph addresses they reference: traversal
// roots from hclsyntax Variables() become var./local./data./module./resource
// addresses, or are dropped.

// bodyRefs collects the candidate addresses referenced anywhere in a body,
// including inside nested blocks (lifecycle, dynamic, provisioner, ...).
func bodyRefs(body *hclsyntax.Body) map[string]bool {
	set := map[string]bool{}
	collectBodyRefs(body, set)
	return set
}

func collectBodyRefs(body *hclsyntax.Body, set map[string]bool) {
	for _, attr := range body.Attributes {
		exprRefs(attr.Expr, set)
	}
	for _, block := range body.Blocks {
		collectBodyRefs(block.Body, set)
	}
}

// exprRefs adds the candidate addresses referenced by one expression to set.
func exprRefs(expr hclsyntax.Expression, set map[string]bool) {
	for _, traversal := range expr.Variables() {
		if addr, ok := refAddr(traversal); ok {
			set[addr] = true
		}
	}
}

// refAddr maps a traversal to a candidate graph address. Roots count/each/
// path/terraform/self are meta-references, not config objects, and are
// dropped; so are traversals too short to address anything (a bare "var").
// The address is only a candidate — the caller keeps it solely when a node
// with that address exists.
func refAddr(traversal hcl.Traversal) (string, bool) {
	switch root := traversal.RootName(); root {
	case "count", "each", "path", "terraform", "self":
		return "", false
	case "var", "local", "module":
		name, ok := attrStep(traversal, 1)
		if !ok {
			return "", false
		}
		if root == "var" {
			return "var." + name, true
		}
		return root + "." + name, true
	case "data":
		typ, okT := attrStep(traversal, 1)
		name, okN := attrStep(traversal, 2)
		if !okT || !okN {
			return "", false
		}
		return "data." + typ + "." + name, true
	default:
		// <type>.<name>: a managed resource if such a node exists.
		name, ok := attrStep(traversal, 1)
		if !ok {
			return "", false
		}
		return root + "." + name, true
	}
}

// attrStep returns the name of traversal step i when it is an attribute step.
func attrStep(traversal hcl.Traversal, i int) (string, bool) {
	if i >= len(traversal) {
		return "", false
	}
	step, ok := traversal[i].(hcl.TraverseAttr)
	if !ok {
		return "", false
	}
	return step.Name, true
}
