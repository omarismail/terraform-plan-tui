// Package assistant routes chat input for the workspace: built-in slash
// commands, and free-form prompts that shell out to a headless claude with
// streamed, human-readable progress.
package assistant

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
)

// RequestKind classifies a routed chat submission.
type RequestKind int

// Routing outcomes for one chat submission.
const (
	RequestEmpty   RequestKind = iota // nothing to do
	RequestSlash                      // a known /command
	RequestUnknown                    // an unrecognized /command
	RequestPrompt                     // free-form text for headless claude
)

// Request is the routed form of one chat submission (the prompt processor).
type Request struct {
	Kind    RequestKind
	Command SlashCommand // Kind == RequestSlash
	Args    string       // text after the slash command
	Prompt  string       // Kind == RequestPrompt: the enriched prompt for claude
	Raw     string       // original input
	Unknown string       // Kind == RequestUnknown: the unrecognized /name
}

// Process routes raw chat input: empty, a known /command, an unknown
// /command, or a free-form prompt. Slash names match case-insensitively
// (Unknown keeps the original spelling for display). Prompts are enriched
// with the working directory and the terraform guardrails before they reach
// claude.
func Process(dir, input string) Request {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return Request{Kind: RequestEmpty, Raw: input}
	}
	if strings.HasPrefix(trimmed, "/") {
		name, args := trimmed[1:], ""
		if i := strings.IndexFunc(name, unicode.IsSpace); i >= 0 {
			name, args = name[:i], strings.TrimSpace(name[i:])
		}
		if cmd, ok := Lookup(strings.ToLower(name)); ok {
			return Request{Kind: RequestSlash, Command: cmd, Args: args, Raw: input}
		}
		return Request{Kind: RequestUnknown, Unknown: "/" + name, Raw: input}
	}
	return Request{Kind: RequestPrompt, Prompt: enrichPrompt(dir, trimmed), Raw: input}
}

// enrichPrompt wraps a free-form prompt with the context and guardrails a
// headless claude needs: where it is working, and that tfaitui — not claude —
// owns the terraform plan/apply lifecycle.
func enrichPrompt(dir, prompt string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return fmt.Sprintf(`You are working in %s, a Terraform project.

Rules:
- Prefer editing the *.tf files in this directory.
- Do NOT run terraform plan, terraform apply, or terraform destroy: tfaitui runs those itself and picks up your file changes automatically.
- Running terraform fmt or terraform validate is fine.

Task: %s`, dir, prompt)
}
