package tfplan

import "testing"

// A minimal plan whose only resource-to-resource dependency crosses a module
// boundary AND flows through the module's outputs/locals — so it is invisible
// in the "configuration" references and only recoverable from Terraform's
// resolved prior_state.values.depends_on. Regression guard for cross-module
// edges being dropped.
const crossModulePlan = `{
  "format_version": "1.2",
  "resource_changes": [
    {"address": "btp_subaccount.self", "type": "btp_subaccount", "name": "self",
     "change": {"actions": ["create"]}},
    {"address": "module.namings.random_uuid.self", "type": "random_uuid", "name": "self",
     "module_address": "module.namings", "change": {"actions": ["create"]}}
  ],
  "prior_state": {
    "values": {
      "root_module": {
        "resources": [
          {"address": "btp_subaccount.self",
           "depends_on": ["module.namings.random_uuid.self"]}
        ],
        "child_modules": [
          {"address": "module.namings",
           "resources": [{"address": "module.namings.random_uuid.self"}]}
        ]
      }
    }
  }
}`

func TestParseCrossModuleDeps(t *testing.T) {
	g, err := Parse([]byte(crossModulePlan))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	sub := g.ByBlock["btp_subaccount.self"]
	if sub == nil {
		t.Fatal("missing node btp_subaccount.self")
	}
	if len(sub.DepsOut) != 1 || sub.DepsOut[0] != "module.namings.random_uuid.self" {
		t.Errorf("btp_subaccount.self DepsOut = %v, want [module.namings.random_uuid.self]", sub.DepsOut)
	}

	uuid := g.ByBlock["module.namings.random_uuid.self"]
	if uuid == nil {
		t.Fatal("missing node module.namings.random_uuid.self")
	}
	if len(uuid.DepsIn) != 1 || uuid.DepsIn[0] != "btp_subaccount.self" {
		t.Errorf("random_uuid DepsIn = %v, want [btp_subaccount.self]", uuid.DepsIn)
	}

	// The upstream resource must layer before its dependent.
	if uuid.Layer >= sub.Layer {
		t.Errorf("layers: uuid=%d sub=%d, want uuid < sub", uuid.Layer, sub.Layer)
	}
}
