package tfconfig

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func load(t *testing.T, dir string) *Graph {
	t.Helper()
	g, err := Load(dir)
	if err != nil {
		t.Fatalf("Load(%s): %v", dir, err)
	}
	return g
}

func TestLoadBasicNodes(t *testing.T) {
	g := load(t, filepath.Join("testdata", "basic"))

	if want := []string{"main.tf", "outputs.tf", "variables.tf"}; !reflect.DeepEqual(g.Files, want) {
		t.Errorf("Files = %v, want %v", g.Files, want)
	}
	if len(g.Diags) != 0 {
		t.Errorf("Diags = %v, want none", g.Diags)
	}
	if len(g.Nodes) != 13 {
		t.Errorf("len(Nodes) = %d, want 13", len(g.Nodes))
	}
	wantCounts := map[Kind]int{
		KindVariable: 3, KindLocal: 4, KindData: 1,
		KindResource: 2, KindModule: 1, KindOutput: 2,
	}
	if got := g.KindCounts(); !reflect.DeepEqual(got, wantCounts) {
		t.Errorf("KindCounts = %v, want %v", got, wantCounts)
	}
	if got := g.ResourceCount(); got != 2 {
		t.Errorf("ResourceCount = %d, want 2", got)
	}

	web := g.ByAddr["aws_instance.web"]
	if web == nil {
		t.Fatal("aws_instance.web missing")
	}
	if web.Kind != KindResource || web.Type != "aws_instance" || web.Name != "web" || web.File != "main.tf" {
		t.Errorf("aws_instance.web fields = %q %q %q %q", web.Kind, web.Type, web.Name, web.File)
	}
	if want := []string{"lifecycle"}; !reflect.DeepEqual(web.Blocks, want) {
		t.Errorf("aws_instance.web Blocks = %v, want %v", web.Blocks, want)
	}
	var names []string
	for _, a := range web.Attrs {
		names = append(names, a.Name)
	}
	if want := []string{"count", "ami", "instance_type", "tags"}; !reflect.DeepEqual(names, want) {
		t.Errorf("aws_instance.web attr order = %v, want %v", names, want)
	}

	ami := g.ByAddr["data.aws_ami.ubuntu"]
	if ami == nil || ami.Kind != KindData || ami.Type != "aws_ami" {
		t.Fatalf("data.aws_ami.ubuntu = %+v", ami)
	}
	if want := []string{"filter"}; !reflect.DeepEqual(ami.Blocks, want) {
		t.Errorf("data node Blocks = %v, want %v", ami.Blocks, want)
	}

	appName := g.ByAddr["var.app_name"]
	if appName == nil || appName.Kind != KindVariable || appName.File != "variables.tf" {
		t.Fatalf("var.app_name = %+v", appName)
	}
	if want := []string{"validation"}; !reflect.DeepEqual(appName.Blocks, want) {
		t.Errorf("var.app_name Blocks = %v, want %v", appName.Blocks, want)
	}
	if appName.DefRange.Filename != "variables.tf" || appName.DefRange.Start.Line != 1 {
		t.Errorf("var.app_name DefRange = %v", appName.DefRange)
	}
}

func TestLoadBasicAttrSource(t *testing.T) {
	g := load(t, filepath.Join("testdata", "basic"))

	attrExpr := func(addr, name string) string {
		t.Helper()
		n := g.ByAddr[addr]
		if n == nil {
			t.Fatalf("%s missing", addr)
		}
		for _, a := range n.Attrs {
			if a.Name == name {
				return a.Expr
			}
		}
		t.Fatalf("%s has no attr %q", addr, name)
		return ""
	}

	if got := attrExpr("var.app_name", "default"); got != `"demo"` {
		t.Errorf("var.app_name default = %q", got)
	}
	if got := attrExpr("var.port", "type"); got != "number" {
		t.Errorf("var.port type = %q", got)
	}
	if got := attrExpr("aws_instance.web", "count"); got != "var.port > 0 ? 2 : 1" {
		t.Errorf("count expr = %q", got)
	}
	if got := attrExpr("aws_eip.ip", "for_each"); got != `toset(["a", "b"])` {
		t.Errorf("for_each expr = %q", got)
	}
	// Multi-line expressions keep their newlines, exactly as written.
	want := "{\n    app  = var.app_name\n    tier = \"web\"\n  }"
	tags := g.ByAddr["local.tags"]
	if tags == nil || len(tags.Attrs) != 1 {
		t.Fatalf("local.tags = %+v", tags)
	}
	if got := tags.Attrs[0].Expr; got != want {
		t.Errorf("local.tags expr = %q, want %q", got, want)
	}
	if tags.Attrs[0].Range.Filename != "main.tf" {
		t.Errorf("local.tags attr range = %v", tags.Attrs[0].Range)
	}
}

func TestLoadBasicEdges(t *testing.T) {
	g := load(t, filepath.Join("testdata", "basic"))

	tests := []struct {
		addr    string
		depsOut []string
	}{
		{"var.app_name", nil}, // validation self-ref removed
		{"var.port", nil},
		{"local.name_prefix", []string{"var.app_name", "var.region"}},
		{"local.full_name", []string{"local.name_prefix"}},
		{"local.tags", []string{"var.app_name"}},
		{"local.ignored_roots", nil},                         // path./terraform. roots ignored
		{"data.aws_ami.ubuntu", []string{"local.full_name"}}, // ref inside nested filter block
		{"aws_instance.web", []string{"data.aws_ami.ubuntu", "local.tags", "var.port"}},
		{"aws_eip.ip", []string{"aws_instance.web"}}, // count.index ignored, aws_s3_bucket.missing dropped
		{"module.dns", []string{"aws_eip.ip", "local.full_name", "var.region"}},
		{"output.instance_ip", []string{"aws_eip.ip"}},
		{"output.dns_name", []string{"module.dns"}},
	}
	for _, tt := range tests {
		n := g.ByAddr[tt.addr]
		if n == nil {
			t.Errorf("%s missing", tt.addr)
			continue
		}
		if !reflect.DeepEqual(n.DepsOut, tt.depsOut) {
			t.Errorf("%s DepsOut = %v, want %v", tt.addr, n.DepsOut, tt.depsOut)
		}
	}

	// provider blocks are skipped, so var.region's dependents exclude them.
	region := g.ByAddr["var.region"]
	if want := []string{"local.name_prefix", "module.dns"}; !reflect.DeepEqual(region.DepsIn, want) {
		t.Errorf("var.region DepsIn = %v, want %v", region.DepsIn, want)
	}
	eip := g.ByAddr["aws_eip.ip"]
	if want := []string{"module.dns", "output.instance_ip"}; !reflect.DeepEqual(eip.DepsIn, want) {
		t.Errorf("aws_eip.ip DepsIn = %v, want %v", eip.DepsIn, want)
	}
}

func TestLoadBasicLayers(t *testing.T) {
	g := load(t, filepath.Join("testdata", "basic"))

	layers := map[string]int{
		"local.ignored_roots": 0,
		"var.app_name":        0,
		"var.port":            0,
		"var.region":          0,
		"local.name_prefix":   1,
		"local.tags":          1,
		"local.full_name":     2,
		"data.aws_ami.ubuntu": 3,
		"aws_instance.web":    4,
		"aws_eip.ip":          5,
		"module.dns":          6,
		"output.instance_ip":  6,
		"output.dns_name":     7,
	}
	for addr, want := range layers {
		if got := g.ByAddr[addr].Layer; got != want {
			t.Errorf("%s Layer = %d, want %d", addr, got, want)
		}
	}
	if got := g.MaxLayer(); got != 7 {
		t.Errorf("MaxLayer = %d, want 7", got)
	}
	// Columns sorted by address, rows assigned top to bottom.
	var col0 []string
	for r := 0; r < g.ColLen(0); r++ {
		n := g.At(0, r)
		col0 = append(col0, n.Addr)
		if n.Row != r {
			t.Errorf("%s Row = %d, want %d", n.Addr, n.Row, r)
		}
	}
	if want := []string{"local.ignored_roots", "var.app_name", "var.port", "var.region"}; !reflect.DeepEqual(col0, want) {
		t.Errorf("column 0 = %v, want %v", col0, want)
	}
}

func TestNavigation(t *testing.T) {
	g := load(t, filepath.Join("testdata", "basic"))

	if n := g.At(-1, 0); n != nil {
		t.Errorf("At(-1,0) = %v, want nil", n)
	}
	if n := g.At(0, 99); n != nil {
		t.Errorf("At(0,99) = %v, want nil", n)
	}
	if l := g.ColLen(99); l != 0 {
		t.Errorf("ColLen(99) = %d, want 0", l)
	}
	col, row, ok := g.Locate("aws_instance.web")
	if !ok {
		t.Fatal("Locate(aws_instance.web) not found")
	}
	if g.At(col, row) != g.ByAddr["aws_instance.web"] {
		t.Errorf("Locate/At disagree: (%d,%d)", col, row)
	}
	if _, _, ok := g.Locate("nope.nope"); ok {
		t.Error("Locate(nope.nope) = ok, want !ok")
	}
}

func TestDuplicateAddressKeepsFirst(t *testing.T) {
	g := load(t, filepath.Join("testdata", "dupes"))

	if len(g.Nodes) != 2 {
		t.Errorf("len(Nodes) = %d, want 2", len(g.Nodes))
	}
	region := g.ByAddr["var.region"]
	if region.File != "a.tf" {
		t.Errorf("var.region kept from %s, want a.tf", region.File)
	}
	if len(region.Attrs) != 1 || region.Attrs[0].Expr != `"us-east-1"` {
		t.Errorf("var.region attrs = %+v, want the a.tf definition", region.Attrs)
	}
	var found bool
	for _, d := range g.Diags {
		if strings.Contains(d.Summary, "Duplicate address var.region") {
			found = true
		}
	}
	if !found {
		t.Errorf("Diags = %v, want a duplicate-address diagnostic", g.Diags)
	}
}

func TestBrokenFileResilience(t *testing.T) {
	g := load(t, filepath.Join("testdata", "broken"))

	if !g.Diags.HasErrors() {
		t.Error("Diags has no errors, want parse errors from bad.tf")
	}
	survivor := g.ByAddr["random_pet.survivor"]
	if survivor == nil {
		t.Fatal("random_pet.survivor missing: bad.tf aborted the load")
	}
	if want := []string{"var.kept"}; !reflect.DeepEqual(survivor.DepsOut, want) {
		t.Errorf("survivor DepsOut = %v, want %v", survivor.DepsOut, want)
	}
}

func TestLoadFiltering(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("main.tf", "variable \"a\" {}\n")
	write(".hidden.tf", "variable \"hidden\" {}\n")
	write("notes.txt", "not terraform\n")
	if err := os.Mkdir(filepath.Join(dir, "modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "modules", "sub.tf"), []byte("variable \"nested\" {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	g := load(t, dir)
	if want := []string{"main.tf"}; !reflect.DeepEqual(g.Files, want) {
		t.Errorf("Files = %v, want %v", g.Files, want)
	}
	if len(g.Nodes) != 1 || g.ByAddr["var.a"] == nil {
		t.Errorf("Nodes = %v, want just var.a", g.Nodes)
	}
}

func TestLoadErrors(t *testing.T) {
	if _, err := Load(filepath.Join("testdata", "does-not-exist")); err == nil {
		t.Error("Load(missing dir) = nil error")
	}
	empty := t.TempDir()
	if err := os.WriteFile(filepath.Join(empty, "readme.md"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(empty); err == nil || !strings.Contains(err.Error(), "no .tf files") {
		t.Errorf("Load(no .tf files) err = %v, want no-.tf-files error", err)
	}
}

func TestLoadMediumExample(t *testing.T) {
	g := load(t, filepath.Join("..", "..", "examples", "medium"))

	if want := []string{"main.tf", "providers.tf"}; !reflect.DeepEqual(g.Files, want) {
		t.Errorf("Files = %v, want %v", g.Files, want)
	}
	if len(g.Diags) != 0 {
		t.Errorf("Diags = %v, want none", g.Diags)
	}
	if got := g.ResourceCount(); got != 9 {
		t.Errorf("ResourceCount = %d, want 9", got)
	}
	if got := g.KindCounts(); !reflect.DeepEqual(got, map[Kind]int{KindResource: 9}) {
		t.Errorf("KindCounts = %v, want only resources", got)
	}
	layers := map[string]int{
		"random_id.seed":              0,
		"random_pet.org":              0,
		"random_integer.port":         1,
		"random_password.db_password": 1,
		"random_pet.service":          1,
		"random_string.api_key":       1,
		"random_uuid.trace_id":        1,
		"random_password.master":      2,
		"random_pet.release":          2,
	}
	for addr, want := range layers {
		n := g.ByAddr[addr]
		if n == nil {
			t.Errorf("%s missing", addr)
			continue
		}
		if n.Layer != want {
			t.Errorf("%s Layer = %d, want %d", addr, n.Layer, want)
		}
	}
	release := g.ByAddr["random_pet.release"]
	if want := []string{"random_integer.port", "random_pet.service"}; !reflect.DeepEqual(release.DepsOut, want) {
		t.Errorf("release DepsOut = %v, want %v", release.DepsOut, want)
	}
}
