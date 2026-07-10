# tfaitui

An agentic terminal UI for Terraform — navigate your configuration as a graph,
run `validate` / `plan` / `apply` from hotkeys, and hand the editing to a
headless [claude](https://claude.com/claude-code) from a built-in chat box.

![plan explorer demo](docs/demo.gif)

A Terraform configuration is a **graph**, and a plan is a **proposed change
over that graph**. `tfaitui` puts that structure on screen and keeps it there
through the whole loop — edit → validate → plan → apply — instead of making you
reconstruct it from pages of scrolling text.

```sh
cd your-terraform-directory
tfaitui .
```

## The workspace

`tfaitui <dir>` opens a workspace of **panes**, each a dedicated TUI over one
artifact of the Terraform lifecycle:

| Pane | Tab | Shows | When |
|------|-----|-------|------|
| **Config** | `1` | your `.tf` files as a layered dependency graph — variables, locals, data sources, resources, modules, outputs | always |
| **State**  | `2` | the current state (`terraform show -json`) as the same kind of graph, with attribute values | always |
| **Plan**   | `3` | the classic plan explorer with color-coded before → after diffs | after `p`, until you apply |
| **Output** | — | a small read-only log tail docked at the bottom | while a command streams |

Everything is graph-first: resources with no dependencies sit on the left,
dependents grow rightward, `←`/`→` follow the edges, and `space` unfolds any
node in place — attributes as written in the Config pane, live values in the
State pane, before → after diffs in the Plan pane.

### Editing

In the Config pane, `e` opens an editor on the selected object — a variable's
`default`, a resource or data-source attribute — and writes your change back
into the `.tf` file (atomically, preserving comments and formatting). The graph
reloads immediately.

### The terraform loop

- `v` — `terraform validate`. The Output pane streams the result.
- `p` — `terraform plan`. When it succeeds with changes, the Plan pane appears
  and focuses so you can walk the proposed change; a plan with no changes just
  tells you so.
- `a` — `terraform apply` of exactly the plan you reviewed (enabled only while
  that plan is fresh — editing any file marks it `Plan*` stale until you re-plan).
  On success the Plan pane retires, the State pane refreshes, and you're back
  to config ↔ state.

The Output pane auto-closes when a command succeeds, with two deliberate
deviations: on failure it stays open so you can read the error, and
slash-command output is a sticky placeholder so you can read the reply —
`esc` dismisses either.

### The chat box

`:` (or `i`) focuses the prompt line at the bottom, just like a coding agent:

- **Free-form prompts** are routed through a prompt processor and shelled out
  to your selected **coding agent** — `claude` by default — running headless in
  your terraform directory. A spinner shows the agent working and its actions
  stream live into the Output pane. Because `tfaitui` **watches every `.tf`
  file**, the Config pane re-renders in real time as the agent edits — ask
  *"move my variables into their own file"* and watch the graph reorganize.
- **`/coding` picks the agent.** Bare `/coding` opens a picker (`↑`/`↓` +
  `enter`); `/coding codex` switches directly. Each agent runs headless with a
  live feed:

  | Agent | Invocation | Override |
  |-------|------------|----------|
  | `claude` (default) | `claude -p --output-format stream-json --permission-mode acceptEdits` | `$TFAITUI_CLAUDE` |
  | `opencode` | `opencode run --print-logs` | `$TFAITUI_OPENCODE` |
  | `codex` | `codex exec --sandbox workspace-write` | `$TFAITUI_CODEX` |

- **Slash commands** (all but `/coding` are placeholders today, wired for
  what's next):

  | Command | Purpose |
  |---------|---------|
  | `/coding` | choose the coding agent: claude · opencode · codex |
  | `/doctor` | diagnose the configuration — providers, fmt/validate status, deprecations |
  | `/format` | reorganize files into conventional layout (`variables.tf`, `outputs.tf`, …) |
  | `/test` | scaffold and run `terraform test` |
  | `/upgrade` | Terraform / provider / module version upgrades |
  | `/search` | resource discovery and import-block generation |

## Install

```sh
go install github.com/omarismail/terraform-plan-tui/cmd/tfaitui@latest
# or from a checkout
make build   # -> ./tfaitui
```

Requires Go 1.24+. The workspace shells out to `terraform` on your PATH
(override with `$TFAITUI_TERRAFORM`) and, for chat prompts, to the coding
agent selected with `/coding` — `claude`, `opencode`, or `codex` (overrides:
`$TFAITUI_CLAUDE`, `$TFAITUI_OPENCODE`, `$TFAITUI_CODEX`). The standalone plan
explorer needs none of them when you feed it plan JSON.

## Keys

Global (workspace):

| Key | Action |
|-----|--------|
| `1` `2` `3` / `tab` | switch panes |
| `v` / `p` / `a` | terraform validate / plan / apply |
| `:` / `i` | focus the chat box (`enter` submits, `esc` leaves) |
| `?` | help (lists per-pane keys too) |
| `q` / `ctrl-c` | quit (asks to confirm while a plan or apply is running) |

In any graph pane:

| Key | Action |
|-----|--------|
| `↑ ↓` / `k j` | move within a layer |
| `← →` / `h l` | move across layers, following dependency edges |
| `space` | expand / collapse the selected node · `g`/`G` top/bottom |
| `/` `x` | **Config/Plan panes**: search by address · collapse all |
| `e` | **Config pane**: edit the selected object's attributes |
| `[` `]` | **State/Plan panes**: cycle `count`/`for_each` instances |
| `t` `n` `u` | **Plan pane**: list view · changes-only · unchanged attrs |

## Plan explorer mode

The original `tfplantui` experience is unchanged — point `tfaitui` at a plan
instead of a directory:

```sh
terraform plan -out=plan.tfplan
tfaitui plan.tfplan                          # binary plan (runs terraform show -json)
tfaitui plan.json                            # plan JSON
terraform show -json plan.tfplan | tfaitui - # stdin
tfaitui -summary plan.json                   # non-interactive summary (CI)
```

Color carries one thing — the **action**: `+` green create, `~` amber update,
`-` red destroy, `±` purple replace, `*` yellow mixed, `·` dim no-op. The
cursor reads by contrast (dark card, bright text), and dependency arrows are
drawn on demand for the selected node only.

## Use as a library

The plan explorer is also an embeddable Go package — any CLI can hang it off a
flag:

```go
import "github.com/omarismail/terraform-plan-tui"

func runPlanExplorer(planPath string) error {
	// planPath may be a binary plan file, plan JSON, or "-" for stdin.
	return tfplantui.Run(planPath)
}
```

```go
func Run(path string, opts ...Option) error
func RunJSON(planJSON []byte, opts ...Option) error
func Summary(w io.Writer, path string, opts ...Option) error
// Options: WithAltScreen, WithTerraformPath, WithPlanName, WithProgramOptions
```

## Examples

Three plans are checked in under `examples/`, all using only the
`hashicorp/random` provider so they are fully local and reproducible:

| Example | Shape | Changes |
|---------|-------|---------|
| `simple` | 6 resources, 3 layers | a fresh plan — all creates |
| `medium` | ~10 blocks / 28 instances | create / replace / delete / no-op |
| `large`  | 64 blocks / ~400 instances, 5 layers | ~200 add, ~180 destroy, 138 replace |

```sh
go run ./cmd/tfaitui examples/medium/plan.json   # plan explorer, no terraform needed
go run ./cmd/tfaitui examples/medium             # full workspace (needs terraform)
examples/generate.sh all                         # regenerate the plans
```

## How it works

- **Config graph** (`internal/tfconfig`): parses the directory's `.tf` files
  with HCL, one node per block (plus one per `locals` entry), edges from the
  expression references, and edits written back through `hclwrite` so file
  layout and comments survive.
- **State graph** (`internal/tfstate`): decodes `terraform show -json`,
  grouping instances into blocks and wiring `depends_on`.
- **Plan graph** (`internal/tfplan`): reads `resource_changes` +
  `configuration` from plan JSON; diffs thread `after_unknown` and the
  sensitive-value trees (sensitive values are redacted, never printed).
- **Layout** (`internal/dag`): nodes are columned by longest dependency path —
  a Sugiyama-style layering shared by all three graphs — and rendered by one
  card-grid widget (`internal/graphgrid`), windowed so large graphs stay fast.
- **Processes** (`internal/tfrun`, `internal/assistant`): terraform and claude
  run as line-streamed subprocesses in their own process groups (interrupts
  are delivered gracefully so terraform can release its state lock);
  `internal/tfwatch` debounces file events into reloads.
- **UI** (`internal/ui`, `internal/workspace`):
  [Bubble Tea](https://github.com/charmbracelet/bubbletea) models — the plan
  explorer embeds unchanged inside the workspace's Plan pane.

## Development

```sh
go test ./...                                                  # unit + headless-TUI tests
TFPLAN_DUMP=1 go test ./internal/ui -run TestDumpVisual -v     # eyeball the plan explorer
TFAITUI_DUMP=1 go test ./internal/workspace -run TestDump -v   # eyeball the workspace
```

## License

MIT — see [LICENSE](LICENSE).
