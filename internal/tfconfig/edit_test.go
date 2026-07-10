package tfconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// editDir copies the edit fixture into a temp dir so tests can write to it.
func editDir(t *testing.T) string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("testdata", "edit", "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), src, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func readMain(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func attrByName(t *testing.T, g *Graph, addr, name string) Attr {
	t.Helper()
	n := g.ByAddr[addr]
	if n == nil {
		t.Fatalf("%s missing", addr)
	}
	for _, a := range n.Attrs {
		if a.Name == name {
			return a
		}
	}
	t.Fatalf("%s has no attr %q (attrs: %+v)", addr, name, n.Attrs)
	return Attr{}
}

func TestSetAttributeRewrite(t *testing.T) {
	dir := editDir(t)
	before := readMain(t, dir)
	g := load(t, dir)

	if err := SetAttribute(g, "random_pet.name", "length", "3"); err != nil {
		t.Fatalf("SetAttribute: %v", err)
	}

	// The rename must land the complete new content: byte-identical to the
	// original except the one rewritten expression (comments, other blocks,
	// formatting all preserved — and no partial file observable).
	want := strings.Replace(before, "length = 2", "length = 3", 1)
	if got := readMain(t, dir); got != want {
		t.Errorf("file after edit:\n%s\nwant:\n%s", got, want)
	}

	reloaded := load(t, dir)
	if got := attrByName(t, reloaded, "random_pet.name", "length").Expr; got != "3" {
		t.Errorf("reloaded length = %q, want %q", got, "3")
	}
}

func TestSetAttributeAppendMissing(t *testing.T) {
	dir := editDir(t)
	g := load(t, dir)

	if err := SetAttribute(g, "var.app_name", "default", `"demo"`); err != nil {
		t.Fatalf("SetAttribute: %v", err)
	}

	reloaded := load(t, dir)
	if got := attrByName(t, reloaded, "var.app_name", "default").Expr; got != `"demo"` {
		t.Errorf("appended default = %q, want %q", got, `"demo"`)
	}
	if got := attrByName(t, reloaded, "var.app_name", "type").Expr; got != "string" {
		t.Errorf("type attr = %q, want preserved", got)
	}
	content := readMain(t, dir)
	for _, comment := range []string{"# leading comment stays", "# inline comment stays", "# local comment stays"} {
		if !strings.Contains(content, comment) {
			t.Errorf("comment %q lost:\n%s", comment, content)
		}
	}
}

func TestSetAttributeLocal(t *testing.T) {
	dir := editDir(t)
	g := load(t, dir)

	if err := SetAttribute(g, "local.greeting", "greeting", `"hi"`); err != nil {
		t.Fatalf("SetAttribute: %v", err)
	}

	reloaded := load(t, dir)
	if got := attrByName(t, reloaded, "local.greeting", "greeting").Expr; got != `"hi"` {
		t.Errorf("local.greeting = %q, want %q", got, `"hi"`)
	}
	if got := attrByName(t, reloaded, "local.count_of", "count_of").Expr; got != "3" {
		t.Errorf("local.count_of = %q, want untouched", got)
	}
	if !strings.Contains(readMain(t, dir), "# local comment stays") {
		t.Error("locals comment lost")
	}
}

func TestSetAttributeLocalWrongName(t *testing.T) {
	dir := editDir(t)
	g := load(t, dir)
	before := readMain(t, dir)

	if err := SetAttribute(g, "local.greeting", "other", "1"); err == nil {
		t.Error("SetAttribute(local, wrong name) = nil error")
	}
	if got := readMain(t, dir); got != before {
		t.Error("file changed on rejected local edit")
	}
}

func TestSetAttributeInvalidExpr(t *testing.T) {
	dir := editDir(t)
	g := load(t, dir)
	before := readMain(t, dir)

	tests := []struct{ name, expr string }{
		{"length", "(("},
		{"length", ""},
		{"bad name", "1"},
	}
	for _, tt := range tests {
		if err := SetAttribute(g, "random_pet.name", tt.name, tt.expr); err == nil {
			t.Errorf("SetAttribute(%q, %q) = nil error", tt.name, tt.expr)
		}
	}
	if got := readMain(t, dir); got != before {
		t.Error("file changed on rejected edits")
	}
}

func TestSetAttributeBlockVanished(t *testing.T) {
	dir := editDir(t)
	g := load(t, dir)

	// Simulate an external edit that removes the blocks after Load.
	shrunk := "variable \"app_name\" {\n  type = string\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(shrunk), 0o644); err != nil {
		t.Fatal(err)
	}

	err := SetAttribute(g, "random_pet.name", "length", "3")
	if err == nil || !strings.Contains(err.Error(), "random_pet.name") {
		t.Errorf("vanished resource err = %v, want error naming random_pet.name", err)
	}
	err = SetAttribute(g, "local.greeting", "greeting", `"hi"`)
	if err == nil || !strings.Contains(err.Error(), "local.greeting") {
		t.Errorf("vanished local err = %v, want error naming local.greeting", err)
	}
	if got := readMain(t, dir); got != shrunk {
		t.Error("file changed on failed edits")
	}
}

func TestSetAttributeRereadsDisk(t *testing.T) {
	dir := editDir(t)
	g := load(t, dir)

	// A change written after Load must survive the edit: SetAttribute re-reads
	// the file at call time instead of trusting bytes captured at Load.
	appended := readMain(t, dir) + "\n# appended after load\n"
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(appended), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := SetAttribute(g, "random_pet.name", "length", "5"); err != nil {
		t.Fatalf("SetAttribute: %v", err)
	}
	content := readMain(t, dir)
	if !strings.Contains(content, "# appended after load") {
		t.Error("post-load external change lost: stale bytes written")
	}
	if !strings.Contains(content, "length = 5") {
		t.Errorf("edit missing:\n%s", content)
	}
}

func TestSetAttributeMultilineExpr(t *testing.T) {
	dir := editDir(t)
	g := load(t, dir)

	expr := "{\n    seed = \"fixed\"\n  }"
	if err := SetAttribute(g, "random_pet.name", "keepers", expr); err != nil {
		t.Fatalf("SetAttribute: %v", err)
	}

	reloaded := load(t, dir)
	got := attrByName(t, reloaded, "random_pet.name", "keepers").Expr
	if !strings.Contains(got, "\n") || !strings.Contains(got, `seed = "fixed"`) {
		t.Errorf("multi-line keepers = %q", got)
	}
}

func TestSetAttributeThroughSymlink(t *testing.T) {
	// A .tf file symlinked into the config dir (shared multi-env layout) must
	// have its target rewritten in place; replacing the link with a regular
	// file would silently fork the shared config.
	src, err := os.ReadFile(filepath.Join("testdata", "edit", "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	shared := t.TempDir()
	target := filepath.Join(shared, "main.tf")
	if err := os.WriteFile(target, src, 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	link := filepath.Join(dir, "main.tf")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	g := load(t, dir)

	if err := SetAttribute(g, "random_pet.name", "length", "4"); err != nil {
		t.Fatalf("SetAttribute: %v", err)
	}

	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("main.tf is no longer a symlink: the link was replaced instead of its target")
	}
	targetContent, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(targetContent), "length = 4") {
		t.Errorf("edit did not land in the symlink target:\n%s", targetContent)
	}
	if got := readMain(t, dir); got != string(targetContent) {
		t.Errorf("link and target diverged:\n%s\nvs:\n%s", got, targetContent)
	}
}

func TestSetAttributeUnknownAddr(t *testing.T) {
	dir := editDir(t)
	g := load(t, dir)

	if err := SetAttribute(g, "nope.nope", "x", "1"); err == nil {
		t.Error("SetAttribute(unknown addr) = nil error")
	}
}
