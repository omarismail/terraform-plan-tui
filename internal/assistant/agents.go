package assistant

// agents.go answers: which headless coding CLIs can a chat prompt shell out
// to, and how is each one invoked? The workspace's /coding command picks one;
// prompts then run through StartTurn with the selected agent.

import "strings"

// CodingAgent is one supported headless coding CLI. Every agent is invoked
// non-interactively in the Terraform directory and must stream a live feed of
// its work (the output pane shows it line by line).
type CodingAgent struct {
	Name    string // selector + display name: "claude", "opencode", "codex"
	Summary string // one-liner for the /coding picker

	// Env names the variable that overrides the binary path (the binary
	// otherwise resolves to Name on PATH).
	Env string

	// argv builds the headless argument list for a prompt, binary excluded.
	argv func(prompt string) []string

	// decodeJSON marks agents that emit claude-style stream-json: their lines
	// go through decodeLine. All other agents stream human-readable text that
	// passes through as-is.
	decodeJSON bool
}

// agents holds the selectable coding agents in display order. claude is first
// and is the default.
var agents = []CodingAgent{
	{
		Name:    "claude",
		Summary: "Claude Code (Anthropic) — the default",
		Env:     "TFAITUI_CLAUDE",
		argv: func(prompt string) []string {
			// stream-json is required: plain `claude -p` buffers all output
			// until the turn ends, leaving the live feed empty for minutes.
			return []string{"-p", "--output-format", "stream-json", "--verbose",
				"--permission-mode", "acceptEdits", prompt}
		},
		decodeJSON: true,
	},
	{
		Name:    "opencode",
		Summary: "opencode — headless via `opencode run`",
		Env:     "TFAITUI_OPENCODE",
		argv: func(prompt string) []string {
			// `opencode run` streams the response as it is produced;
			// --print-logs adds the tool/step activity to the feed.
			return []string{"run", "--print-logs", prompt}
		},
	},
	{
		Name:    "codex",
		Summary: "Codex CLI (OpenAI) — headless via `codex exec`",
		Env:     "TFAITUI_CODEX",
		argv: func(prompt string) []string {
			// `codex exec` streams progress as plain text. workspace-write
			// keeps edits sandboxed to the directory; --skip-git-repo-check
			// because a Terraform directory need not be a git repository.
			return []string{"exec", "--color", "never",
				"--sandbox", "workspace-write", "--skip-git-repo-check", prompt}
		},
	},
}

// CodingAgents returns the selectable agents in display order. The result is
// a copy — callers cannot mutate the registry.
func CodingAgents() []CodingAgent {
	out := make([]CodingAgent, len(agents))
	copy(out, agents)
	return out
}

// LookupAgent finds an agent by name, case-insensitively.
func LookupAgent(name string) (CodingAgent, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, a := range agents {
		if a.Name == name {
			return a, true
		}
	}
	return CodingAgent{}, false
}

// DefaultAgent is the coding agent used until /coding selects another.
func DefaultAgent() CodingAgent { return agents[0] }
