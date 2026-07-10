package assistant

// commands.go answers: which built-in /commands exist? All are placeholders
// today — the workspace shows Placeholder text instead of executing anything.

// SlashCommand is a built-in /command. All commands are placeholders today:
// the workspace displays Placeholder text when one is invoked.
type SlashCommand struct {
	Name        string // without the slash, e.g. "doctor"
	Summary     string // one-liner for listings and help
	Placeholder string // multi-line "what this will do" text
}

// registry holds the commands in display order. Placeholder text describes
// intended behavior; nothing is executed yet.
var registry = []SlashCommand{
	{
		Name:    "doctor",
		Summary: "diagnose the configuration: providers, fmt/validate, deprecations",
		Placeholder: `/doctor is a placeholder — when implemented it will diagnose the current configuration:

  • provider requirements and required_version constraints
  • terraform fmt and terraform validate status
  • deprecated syntax and arguments
  • providers and modules missing version pins`,
	},
	{
		Name:    "format",
		Summary: "reorganize files into conventional layout and run terraform fmt",
		Placeholder: `/format is a placeholder — when implemented it will reorganize this configuration into the conventional layout:

  • move variables into variables.tf and outputs into outputs.tf
  • collect terraform/provider requirements into versions.tf
  • run terraform fmt across the directory`,
	},
	{
		Name:    "test",
		Summary: "scaffold and run terraform test suites",
		Placeholder: `/test is a placeholder — when implemented it will work with native Terraform tests:

  • scaffold *.tftest.hcl suites for this configuration
  • run terraform test and summarize the results`,
	},
	{
		Name:    "upgrade",
		Summary: "manage Terraform, provider, and module version upgrades",
		Placeholder: `/upgrade is a placeholder — when implemented it will manage version upgrades:

  • check Terraform, provider, and module versions against latest releases
  • propose constraint bumps and walk through breaking changes`,
	},
	{
		Name:    "search",
		Summary: "discover existing resources and generate import blocks",
		Placeholder: `/search is a placeholder — when implemented it will discover existing infrastructure:

  • search the provider account for resources not yet in state
  • generate import blocks and matching configuration`,
	},
	{
		Name:    "coding",
		Summary: "choose the coding agent for prompts: claude, opencode, codex",
		Placeholder: `/coding selects which headless coding agent chat prompts shell out to:

  • /coding           open the agent picker (↑/↓ + enter)
  • /coding codex     switch directly by name

  agents: claude (default) · opencode · codex`,
	},
}

// Commands returns the slash-command registry in display order:
// doctor, format, test, upgrade, search. The result is a copy — callers
// cannot mutate the registry.
func Commands() []SlashCommand {
	out := make([]SlashCommand, len(registry))
	copy(out, registry)
	return out
}

// Lookup finds a command by name (without the slash).
func Lookup(name string) (SlashCommand, bool) {
	for _, c := range registry {
		if c.Name == name {
			return c, true
		}
	}
	return SlashCommand{}, false
}
