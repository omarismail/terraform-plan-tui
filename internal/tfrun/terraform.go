package tfrun

// This file answers: how is the terraform CLI invoked — which binary, which
// arguments, which environment — plus the synchronous `terraform show` helpers.

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Kind identifies which terraform command a Run executes.
type Kind string

// The terraform commands tfrun can stream.
const (
	KindValidate Kind = "validate"
	KindPlan     Kind = "plan"
	KindApply    Kind = "apply"
)

// binaryEnv overrides the terraform binary; tests point it at stub scripts.
const binaryEnv = "TFAITUI_TERRAFORM"

// binary resolves the terraform executable: $TFAITUI_TERRAFORM when set, else
// "terraform" on PATH.
func binary() string {
	if b := os.Getenv(binaryEnv); b != "" {
		return b
	}
	return "terraform"
}

// commandEnv is the subprocess environment: the parent's, plus
// TF_IN_AUTOMATION=1 so terraform drops interactive hints from its output.
func commandEnv() []string {
	return append(os.Environ(), "TF_IN_AUTOMATION=1")
}

// commandArgs builds the fixed argument table for a run kind. planFile feeds
// plan's -out flag and apply's positional plan argument; validate ignores it.
func commandArgs(kind Kind, planFile string) ([]string, error) {
	switch kind {
	case KindValidate:
		return []string{"validate", "-no-color"}, nil
	case KindPlan:
		return []string{"plan", "-input=false", "-no-color", "-out=" + planFile}, nil
	case KindApply:
		return []string{"apply", "-input=false", "-no-color", planFile}, nil
	}
	return nil, fmt.Errorf("unknown terraform run kind %q", kind)
}

// ShowStateJSON runs `terraform show -json` (current state) in dir and returns
// its stdout. Synchronous: callers wrap it in a tea.Cmd rather than calling it
// on the UI goroutine.
func ShowStateJSON(ctx context.Context, dir string) ([]byte, error) {
	return runCapture(ctx, dir, "show", "-json")
}

// ShowPlanJSON runs `terraform show -json <planFile>` in dir and returns its
// stdout. Synchronous, same contract as ShowStateJSON.
func ShowPlanJSON(ctx context.Context, dir, planFile string) ([]byte, error) {
	return runCapture(ctx, dir, "show", "-json", planFile)
}

// runCapture executes terraform and returns its stdout, folding stderr into
// the error on failure.
func runCapture(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, binary(), args...)
	cmd.Dir = dir
	cmd.Env = commandEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("terraform %s: %w\n%s", strings.Join(args, " "), err, msg)
		}
		return nil, fmt.Errorf("terraform %s: %w", strings.Join(args, " "), err)
	}
	return stdout.Bytes(), nil
}
