package tfconfig

import (
	"reflect"
	"sort"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// refsOf parses src as an expression and returns its candidate addresses, sorted.
func refsOf(t *testing.T, src string) []string {
	t.Helper()
	expr, diags := hclsyntax.ParseExpression([]byte(src), "test.tf", hcl.InitialPos)
	if diags.HasErrors() {
		t.Fatalf("parse %q: %s", src, diags.Error())
	}
	set := map[string]bool{}
	exprRefs(expr, set)
	var addrs []string
	for a := range set {
		addrs = append(addrs, a)
	}
	sort.Strings(addrs)
	return addrs
}

func TestExprRefs(t *testing.T) {
	tests := []struct {
		expr string
		want []string
	}{
		{`var.app`, []string{"var.app"}},
		{`var`, nil}, // bare root addresses nothing
		{`local.a + local.b`, []string{"local.a", "local.b"}},
		{`data.aws_ami.ubuntu.id`, []string{"data.aws_ami.ubuntu"}},
		{`data.aws_ami`, nil}, // too short to address a data node
		{`module.dns.fqdn`, []string{"module.dns"}},
		{`aws_instance.web[0].id`, []string{"aws_instance.web"}},
		{`aws_eip.ip["a"].public_ip`, []string{"aws_eip.ip"}},
		{`count.index`, nil},
		{`each.key`, nil},
		{`path.module`, nil},
		{`terraform.workspace`, nil},
		{`self.private_ip`, nil},
		{`"${var.a}-${random_pet.x.id}"`, []string{"random_pet.x", "var.a"}},
		{`[for s in var.subnets : s.id]`, []string{"var.subnets"}},
		{`aws_instance.web[count.index].id`, []string{"aws_instance.web"}},
	}
	for _, tt := range tests {
		if got := refsOf(t, tt.expr); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("refs(%s) = %v, want %v", tt.expr, got, tt.want)
		}
	}
}
