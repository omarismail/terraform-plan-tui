package tfstate

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func loadState(t *testing.T, fixture string) *State {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", fixture))
	if err != nil {
		t.Fatalf("read fixture %s: %v", fixture, err)
	}
	s, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse(%s): %v", fixture, err)
	}
	return s
}

func TestParseFixtureNodes(t *testing.T) {
	s := loadState(t, "state.json")

	if s.Empty {
		t.Fatal("Empty = true, want false")
	}
	if s.TerraformVersion != "1.9.0" {
		t.Errorf("TerraformVersion = %q, want 1.9.0", s.TerraformVersion)
	}
	if got := len(s.Nodes); got != 6 {
		t.Errorf("len(Nodes) = %d, want 6 blocks", got)
	}
	if got := s.TotalInstances(); got != 7 {
		t.Errorf("TotalInstances = %d, want 7", got)
	}

	// The count resource groups both instances under one block node.
	web := s.ByAddr["aws_instance.web"]
	if web == nil {
		t.Fatal("missing node aws_instance.web")
	}
	if len(web.Instances) != 2 {
		t.Fatalf("web instances = %d, want 2", len(web.Instances))
	}
	if web.Instances[0].Addr != "aws_instance.web[0]" || web.Instances[0].Index != "0" {
		t.Errorf("web instance 0 = %q index %q, want aws_instance.web[0] / 0",
			web.Instances[0].Addr, web.Instances[0].Index)
	}
	if web.Instances[1].Index != "1" {
		t.Errorf("web instance 1 index = %q, want 1", web.Instances[1].Index)
	}
	if web.Mode != "managed" || web.Type != "aws_instance" || web.Name != "web" || web.Module != "" {
		t.Errorf("web identity = %s/%s/%s module %q", web.Mode, web.Type, web.Name, web.Module)
	}

	// A for_each instance keeps its quoted string index.
	assets := s.ByAddr["aws_s3_bucket.assets"]
	if assets == nil {
		t.Fatal("missing node aws_s3_bucket.assets")
	}
	if len(assets.Instances) != 1 || assets.Instances[0].Index != `"logs"` {
		t.Errorf("assets instances = %+v, want one with index %q", assets.Instances, `"logs"`)
	}

	// Data resources keep their mode and data. address prefix.
	ami := s.ByAddr["data.aws_ami.ubuntu"]
	if ami == nil {
		t.Fatal("missing node data.aws_ami.ubuntu")
	}
	if ami.Mode != "data" {
		t.Errorf("ami mode = %q, want data", ami.Mode)
	}

	// Child-module resources are module-prefixed and record their module.
	subnet := s.ByAddr["module.net.aws_subnet.a"]
	if subnet == nil {
		t.Fatal("missing node module.net.aws_subnet.a")
	}
	if subnet.Module != "module.net" {
		t.Errorf("subnet module = %q, want module.net", subnet.Module)
	}
}

func TestParseFixtureEdges(t *testing.T) {
	s := loadState(t, "state.json")

	// depends_on entries are normalized to block addresses, deduped across
	// instances, and sorted; unknown targets are dropped.
	web := s.ByAddr["aws_instance.web"]
	wantWebOut := []string{"aws_vpc.main", "data.aws_ami.ubuntu", "module.net.aws_subnet.a"}
	if !reflect.DeepEqual(web.DepsOut, wantWebOut) {
		t.Errorf("web DepsOut = %v, want %v", web.DepsOut, wantWebOut)
	}

	db := s.ByAddr["aws_db_instance.db"]
	wantDBOut := []string{"aws_instance.web", "module.net.aws_subnet.a"} // aws_iam_role.missing dropped
	if !reflect.DeepEqual(db.DepsOut, wantDBOut) {
		t.Errorf("db DepsOut = %v, want %v", db.DepsOut, wantDBOut)
	}

	vpc := s.ByAddr["aws_vpc.main"]
	wantVpcIn := []string{"aws_instance.web", "module.net.aws_subnet.a"}
	if !reflect.DeepEqual(vpc.DepsIn, wantVpcIn) {
		t.Errorf("vpc DepsIn = %v, want %v", vpc.DepsIn, wantVpcIn)
	}

	subnet := s.ByAddr["module.net.aws_subnet.a"]
	wantSubnetIn := []string{"aws_db_instance.db", "aws_instance.web"}
	if !reflect.DeepEqual(subnet.DepsIn, wantSubnetIn) {
		t.Errorf("subnet DepsIn = %v, want %v", subnet.DepsIn, wantSubnetIn)
	}
}

func TestParseFixtureLayout(t *testing.T) {
	s := loadState(t, "state.json")

	wantLayer := map[string]int{
		"aws_s3_bucket.assets":    0,
		"aws_vpc.main":            0,
		"data.aws_ami.ubuntu":     0,
		"module.net.aws_subnet.a": 1,
		"aws_instance.web":        2,
		"aws_db_instance.db":      3,
	}
	for addr, want := range wantLayer {
		n := s.ByAddr[addr]
		if n == nil {
			t.Fatalf("missing node %s", addr)
		}
		if n.Layer != want {
			t.Errorf("%s layer = %d, want %d", addr, n.Layer, want)
		}
	}

	if got := s.MaxLayer(); got != 3 {
		t.Errorf("MaxLayer = %d, want 3", got)
	}

	// Columns are sorted by Addr with Row assigned top to bottom.
	wantCol0 := []string{"aws_s3_bucket.assets", "aws_vpc.main", "data.aws_ami.ubuntu"}
	if got := s.ColLen(0); got != len(wantCol0) {
		t.Fatalf("ColLen(0) = %d, want %d", got, len(wantCol0))
	}
	for row, addr := range wantCol0 {
		n := s.At(0, row)
		if n == nil || n.Addr != addr {
			t.Errorf("At(0,%d) = %v, want %s", row, n, addr)
			continue
		}
		if n.Row != row {
			t.Errorf("%s Row = %d, want %d", addr, n.Row, row)
		}
	}
}

func TestParseSensitiveMasking(t *testing.T) {
	s := loadState(t, "state.json")

	db := s.ByAddr["aws_db_instance.db"].Instances[0]
	if got := db.Values["password"]; got != "(sensitive)" {
		t.Errorf("db password = %v, want (sensitive)", got)
	}
	if got := db.Values["username"]; got != "app" {
		t.Errorf("db username = %v, want app (unmasked)", got)
	}

	// A nested marker object (not the bool true) must not mask the key.
	vpc := s.ByAddr["aws_vpc.main"].Instances[0]
	if _, isString := vpc.Values["tags"].(string); isString {
		t.Errorf("vpc tags = %v, want the original map (nested markers ignored)", vpc.Values["tags"])
	}
}

func TestParseEmptyStates(t *testing.T) {
	emptyFixture, err := os.ReadFile(filepath.Join("testdata", "empty.json"))
	if err != nil {
		t.Fatalf("read empty fixture: %v", err)
	}

	tests := []struct {
		name string
		json string
	}{
		{"bare object", `{}`},
		{"no values block", string(emptyFixture)},
		{"values without resources", `{"format_version":"1.0","values":{"root_module":{}}}`},
		{"empty resource arrays", `{"format_version":"1.0","values":{"root_module":{"resources":[],"child_modules":[{"address":"module.empty","resources":[]}]}}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, err := Parse([]byte(tt.json))
			if err != nil {
				t.Fatalf("Parse: %v (empty state must not be an error)", err)
			}
			if !s.Empty {
				t.Error("Empty = false, want true")
			}
			if len(s.Nodes) != 0 || s.TotalInstances() != 0 {
				t.Errorf("Nodes = %v, want none", s.Nodes)
			}
			if got := s.MaxLayer(); got != -1 {
				t.Errorf("MaxLayer = %d, want -1", got)
			}
			if n := s.At(0, 0); n != nil {
				t.Errorf("At(0,0) = %v, want nil", n)
			}
		})
	}
}

func TestParseMalformedJSON(t *testing.T) {
	if _, err := Parse([]byte("not json")); err == nil {
		t.Error("Parse(not json): want error, got nil")
	}
}

func TestParseSelfReferenceDropped(t *testing.T) {
	// depends_on that normalizes to the instance's own block is not an edge.
	src := `{"format_version":"1.0","values":{"root_module":{"resources":[
		{"address":"null_resource.a[0]","mode":"managed","type":"null_resource","name":"a","index":0,
		 "values":{},"sensitive_values":{},"depends_on":["null_resource.a[1]"]},
		{"address":"null_resource.a[1]","mode":"managed","type":"null_resource","name":"a","index":1,
		 "values":{},"sensitive_values":{},"depends_on":["null_resource.a[0]"]}
	]}}}`
	s, err := Parse([]byte(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	n := s.ByAddr["null_resource.a"]
	if n == nil {
		t.Fatal("missing node null_resource.a")
	}
	if len(n.DepsOut) != 0 || len(n.DepsIn) != 0 {
		t.Errorf("self-edges kept: DepsOut=%v DepsIn=%v", n.DepsOut, n.DepsIn)
	}
	if n.Layer != 0 {
		t.Errorf("layer = %d, want 0", n.Layer)
	}
}

func TestBlockAddress(t *testing.T) {
	cases := []struct{ in, want string }{
		{"aws_instance.web", "aws_instance.web"},
		{"aws_instance.web[0]", "aws_instance.web"},
		{`aws_instance.web["logs"]`, "aws_instance.web"},
		// for_each keys may contain '[': strip only the trailing index.
		{`aws_instance.web["a[0]"]`, "aws_instance.web"},
		{`module.net["eu[1]"].aws_subnet.a[2]`, `module.net["eu[1]"].aws_subnet.a`},
		// no well-formed trailing index: leave the address alone.
		{"aws_instance.web[abc]", "aws_instance.web[abc]"},
	}
	for _, c := range cases {
		if got := blockAddress(c.in); got != c.want {
			t.Errorf("blockAddress(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestParseGroupsForEachKeyWithBracket(t *testing.T) {
	// A for_each key containing '[' must group under the real block address,
	// not a truncated one.
	src := `{"format_version":"1.0","values":{"root_module":{"resources":[
		{"address":"aws_instance.web[\"a[0]\"]","mode":"managed","type":"aws_instance","name":"web",
		 "index":"a[0]","values":{},"sensitive_values":{}},
		{"address":"aws_instance.web[\"b\"]","mode":"managed","type":"aws_instance","name":"web",
		 "index":"b","values":{},"sensitive_values":{}}
	]}}}`
	s, err := Parse([]byte(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(s.Nodes) != 1 {
		t.Fatalf("len(Nodes) = %d, want 1 block; got %+v", len(s.Nodes), s.Nodes)
	}
	web := s.ByAddr["aws_instance.web"]
	if web == nil {
		t.Fatal("missing node aws_instance.web")
	}
	if len(web.Instances) != 2 {
		t.Errorf("web instances = %d, want 2", len(web.Instances))
	}
}

func TestParseDeterministic(t *testing.T) {
	a := loadState(t, "state.json")
	b := loadState(t, "state.json")
	for addr, na := range a.ByAddr {
		nb := b.ByAddr[addr]
		if nb == nil || na.Layer != nb.Layer || na.Row != nb.Row {
			t.Errorf("%s placement flapped: (%d,%d) vs (%d,%d)",
				addr, na.Layer, na.Row, nb.Layer, nb.Row)
		}
	}
}
