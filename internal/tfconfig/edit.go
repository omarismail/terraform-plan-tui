package tfconfig

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
)

// This file writes attribute edits back into the .tf sources with hclwrite,
// preserving all other content.

// SetAttribute rewrites (or appends, if absent) attribute name in the block
// addressed by addr, to the raw HCL expression exprSrc.
//
// exprSrc is validated before anything is touched; the target file is re-read
// from disk at call time (it may have changed since Load) and the block is
// located by kind + labels, never by stored ranges. For KindLocal the addressed
// entry inside its locals block is edited. The write is atomic: a temp file in
// the same directory renamed over the original, which also surfaces to
// watchers as one clean event (the same shape as editor rename-swap saves).
func SetAttribute(g *Graph, addr, name, exprSrc string) error {
	node := g.ByAddr[addr]
	if node == nil {
		return fmt.Errorf("no block %q in the loaded config", addr)
	}
	if node.Kind == KindLocal && name != node.Name {
		return fmt.Errorf("%s is a single definition; only %q can be set, not %q", addr, node.Name, name)
	}
	tokens, err := exprTokens(name, exprSrc)
	if err != nil {
		return err
	}

	path := filepath.Join(g.Dir, node.File)
	src, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", node.File, err)
	}
	file, diags := hclwrite.ParseConfig(src, node.File, hcl.InitialPos)
	if diags.HasErrors() {
		return fmt.Errorf("parse %s: %s", node.File, diags.Error())
	}
	body, err := findBlockBody(file, node)
	if err != nil {
		return err
	}
	body.SetAttributeRaw(name, tokens)
	return writeAtomic(path, file.Bytes())
}

// exprTokens validates exprSrc as a standalone HCL expression, then re-parses
// it in attribute position to obtain hclwrite tokens that keep the caller's
// spacing and newlines intact (SetAttributeRaw consumes tokens, not source).
func exprTokens(name, exprSrc string) (hclwrite.Tokens, error) {
	if !hclsyntax.ValidIdentifier(name) {
		return nil, fmt.Errorf("invalid attribute name %q", name)
	}
	if _, diags := hclsyntax.ParseExpression([]byte(exprSrc), "<expr>", hcl.InitialPos); diags.HasErrors() {
		return nil, fmt.Errorf("invalid expression: %s", diags.Error())
	}
	synthetic := name + " = " + exprSrc + "\n"
	file, diags := hclwrite.ParseConfig([]byte(synthetic), "<expr>", hcl.InitialPos)
	if diags.HasErrors() {
		return nil, fmt.Errorf("invalid expression: %s", diags.Error())
	}
	attr := file.Body().GetAttribute(name)
	if attr == nil {
		return nil, fmt.Errorf("invalid expression %q", exprSrc)
	}
	return attr.Expr().BuildTokens(nil), nil
}

// findBlockBody locates node's block in a freshly parsed file by kind and
// labels. The file may have changed since Load, so a missing block is an
// error naming it, never a silent append elsewhere.
func findBlockBody(file *hclwrite.File, node *Node) (*hclwrite.Body, error) {
	if node.Kind == KindLocal {
		for _, block := range file.Body().Blocks() {
			if block.Type() == "locals" && block.Body().GetAttribute(node.Name) != nil {
				return block.Body(), nil
			}
		}
		return nil, fmt.Errorf("%s no longer defined in %s (file changed since load)", node.Addr, node.File)
	}
	var typeName string
	var labels []string
	switch node.Kind {
	case KindVariable:
		typeName, labels = "variable", []string{node.Name}
	case KindOutput:
		typeName, labels = "output", []string{node.Name}
	case KindModule:
		typeName, labels = "module", []string{node.Name}
	case KindResource:
		typeName, labels = "resource", []string{node.Type, node.Name}
	case KindData:
		typeName, labels = "data", []string{node.Type, node.Name}
	default:
		return nil, fmt.Errorf("cannot edit %s blocks", node.Kind)
	}
	block := file.Body().FirstMatchingBlock(typeName, labels)
	if block == nil {
		return nil, fmt.Errorf("block %s no longer in %s (file changed since load)", node.Addr, node.File)
	}
	return block.Body(), nil
}

// writeAtomic replaces path via a temp file in the same directory plus
// os.Rename, so readers and watchers never observe a partial file. The temp
// name is hidden and non-.tf so a concurrent Load cannot pick it up. path is
// resolved through symlinks first — a .tf file linked into a shared directory
// (a common multi-env layout) must have its target rewritten, not the link
// replaced by a divergent regular file — and the temp file lives beside the
// resolved target so the rename never crosses filesystems.
func writeAtomic(path string, data []byte) error {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(resolved), ".tfaitui-edit-*")
	if err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	// Flush to disk before the rename: a crash between the two must leave the
	// old content behind the final name, never a truncated file.
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	// Keep the resolved target's permissions; CreateTemp defaults to 0600.
	if info, err := os.Stat(resolved); err == nil {
		os.Chmod(tmpPath, info.Mode().Perm())
	}
	if err := os.Rename(tmpPath, resolved); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	return nil
}
