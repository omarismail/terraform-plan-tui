package assistant

import (
	"strings"
	"testing"
)

func TestProcessRouting(t *testing.T) {
	dir := t.TempDir()
	tests := []struct {
		name    string
		input   string
		kind    RequestKind
		cmd     string // Command.Name when kind == RequestSlash
		args    string
		unknown string
	}{
		{name: "empty", input: "", kind: RequestEmpty},
		{name: "whitespace only", input: "  \t ", kind: RequestEmpty},
		{name: "known slash", input: "/doctor", kind: RequestSlash, cmd: "doctor"},
		{name: "slash with args", input: "/test -filter=vpc unit", kind: RequestSlash, cmd: "test", args: "-filter=vpc unit"},
		{name: "slash case folded", input: "/Doctor", kind: RequestSlash, cmd: "doctor"},
		{name: "slash padded", input: "  /format  ", kind: RequestSlash, cmd: "format"},
		{name: "slash tab before args", input: "/upgrade\taws", kind: RequestSlash, cmd: "upgrade", args: "aws"},
		{name: "unknown slash", input: "/frobnicate now", kind: RequestUnknown, unknown: "/frobnicate"},
		{name: "unknown keeps spelling", input: "/Frobnicate", kind: RequestUnknown, unknown: "/Frobnicate"},
		{name: "bare slash", input: "/", kind: RequestUnknown, unknown: "/"},
		{name: "prompt", input: "add an s3 bucket", kind: RequestPrompt},
		{name: "prompt with inner slash", input: "rename modules/vpc", kind: RequestPrompt},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Process(dir, tc.input)
			if got.Kind != tc.kind {
				t.Fatalf("Process(%q).Kind = %d, want %d", tc.input, got.Kind, tc.kind)
			}
			if got.Raw != tc.input {
				t.Errorf("Raw = %q, want the original input %q", got.Raw, tc.input)
			}
			if got.Command.Name != tc.cmd {
				t.Errorf("Command.Name = %q, want %q", got.Command.Name, tc.cmd)
			}
			if got.Args != tc.args {
				t.Errorf("Args = %q, want %q", got.Args, tc.args)
			}
			if got.Unknown != tc.unknown {
				t.Errorf("Unknown = %q, want %q", got.Unknown, tc.unknown)
			}
			if tc.kind == RequestPrompt && got.Prompt == "" {
				t.Errorf("Prompt is empty for a free-form input")
			}
			if tc.kind != RequestPrompt && got.Prompt != "" {
				t.Errorf("Prompt = %q, want empty for kind %d", got.Prompt, tc.kind)
			}
		})
	}
}

// TestProcessPromptEnrichment pins the enriched-prompt guardrails: the
// working directory, the original task text, and the do-not-plan/apply rule.
func TestProcessPromptEnrichment(t *testing.T) {
	dir := t.TempDir()
	req := Process(dir, "add an s3 bucket for logs")
	if req.Kind != RequestPrompt {
		t.Fatalf("Kind = %d, want RequestPrompt", req.Kind)
	}
	for _, want := range []string{
		dir,
		"Terraform",
		"*.tf",
		"Do NOT run terraform plan, terraform apply, or terraform destroy",
		"tfaitui",
		"add an s3 bucket for logs",
	} {
		if !strings.Contains(req.Prompt, want) {
			t.Errorf("enriched prompt missing %q:\n%s", want, req.Prompt)
		}
	}
}
