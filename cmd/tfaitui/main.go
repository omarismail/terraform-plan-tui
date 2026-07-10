// Command tfaitui is a Terraform agent TUI. Pointed at a Terraform directory
// it opens a multi-pane workspace: the configuration as a navigable, editable
// dependency graph, the current state, plan-on-demand, terraform
// validate/plan/apply on hotkeys, and a chat box whose prompts drive a
// headless claude while the config pane live-reloads as files change.
// Pointed at a plan file it opens the standalone plan explorer instead.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	tfplantui "github.com/omarismail/terraform-plan-tui"
	"github.com/omarismail/terraform-plan-tui/internal/workspace"
)

const usage = `tfaitui — a Terraform agent TUI

USAGE
  tfaitui [flags] <dir | plan>

  <dir>   a Terraform directory (e.g. ".") — opens the agent workspace:
          config/state/plan panes, v/p/a to validate/plan/apply, and a chat
          box that drives a headless claude, live-rerendering as .tf files
          change.
  <plan>  a plan file, plan JSON, or "-" for plan JSON on stdin — opens the
          standalone plan explorer.

FLAGS
  -summary    with a plan input: print a text summary instead of the TUI
  -h, -help   show this help

KEYS (workspace)
  1/2/3, tab   switch panes: Config · State · Plan
  v / p / a    terraform validate / plan / apply
  arrows/hjkl  navigate the graph    space  expand    e  edit attribute
  : or i       focus the chat box (free prompts go to claude; /doctor,
               /format, /test, /upgrade, /search are built in)
  ?            help    q  quit

EXAMPLES
  tfaitui .                                  # workspace in the current directory
  tfaitui infra/prod                         # any terraform directory
  tfaitui plan.tfplan                        # standalone plan explorer
  terraform show -json plan.tfplan | tfaitui -
  tfaitui -summary plan.json
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "tfaitui: "+err.Error())
		os.Exit(1)
	}
}

func run(args []string) error {
	var (
		summary bool
		path    string
	)
	for _, a := range args {
		switch a {
		case "-h", "-help", "--help":
			fmt.Print(usage)
			return nil
		case "-summary", "--summary":
			summary = true
		default:
			if strings.HasPrefix(a, "-") && a != "-" {
				return fmt.Errorf("unknown flag %q (try -help)", a)
			}
			if path != "" {
				return fmt.Errorf("unexpected extra argument %q (one target at a time)", a)
			}
			path = a
		}
	}
	if path == "" {
		fmt.Print(usage)
		return nil
	}

	// A directory opens the agent workspace; anything else (file, "-") is a
	// plan for the standalone explorer.
	if path != "-" {
		if fi, err := os.Stat(path); err == nil && fi.IsDir() {
			if summary {
				return fmt.Errorf("-summary reads a plan, not a directory (run p inside the workspace instead)")
			}
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return workspace.Run(ctx, path)
		}
	}

	if summary {
		return tfplantui.Summary(os.Stdout, path)
	}
	return tfplantui.Run(path)
}
