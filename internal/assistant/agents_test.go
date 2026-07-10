package assistant

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCodingAgentsRegistry(t *testing.T) {
	want := []string{"claude", "opencode", "codex"}
	got := CodingAgents()
	if len(got) != len(want) {
		t.Fatalf("CodingAgents() returned %d agents, want %d", len(got), len(want))
	}
	for i, a := range got {
		if a.Name != want[i] {
			t.Errorf("CodingAgents()[%d].Name = %q, want %q", i, a.Name, want[i])
		}
		if a.Summary == "" || a.Env == "" || a.argv == nil {
			t.Errorf("agent %q is missing Summary/Env/argv", a.Name)
		}
		if !strings.HasPrefix(a.Env, "TFAITUI_") {
			t.Errorf("agent %q Env = %q, want a TFAITUI_ variable", a.Name, a.Env)
		}
	}
	if DefaultAgent().Name != "claude" {
		t.Errorf("DefaultAgent() = %q, want claude", DefaultAgent().Name)
	}
}

func TestLookupAgent(t *testing.T) {
	for _, in := range []string{"codex", "Codex", "  CODEX  "} {
		a, ok := LookupAgent(in)
		if !ok || a.Name != "codex" {
			t.Errorf("LookupAgent(%q) = %+v, %v; want codex", in, a.Name, ok)
		}
	}
	if _, ok := LookupAgent("gemini"); ok {
		t.Error("LookupAgent(gemini) found an agent")
	}
	if _, ok := LookupAgent(""); ok {
		t.Error(`LookupAgent("") found an agent`)
	}
}

// TestAgentArgv pins each agent's headless invocation: the stub prints one
// argument per line, so the events are the exact argv after the binary.
func TestAgentArgv(t *testing.T) {
	cases := []struct {
		agent string
		want  []string // argv before the trailing prompt
	}{
		{"claude", []string{"-p", "--output-format", "stream-json", "--verbose", "--permission-mode", "acceptEdits"}},
		{"opencode", []string{"run", "--print-logs"}},
		{"codex", []string{"exec", "--color", "never", "--sandbox", "workspace-write", "--skip-git-repo-check"}},
	}
	for _, c := range cases {
		t.Run(c.agent, func(t *testing.T) {
			agent, ok := LookupAgent(c.agent)
			if !ok {
				t.Fatalf("agent %q not registered", c.agent)
			}
			stub := writeAgentStub(t, "#!/bin/sh\nprintf '%s\\n' \"$@\"\n")
			t.Setenv(agent.Env, stub)

			turn, err := StartTurn(context.Background(), t.TempDir(), agent, "do the thing")
			if err != nil {
				t.Fatalf("StartTurn: %v", err)
			}
			got := collectLines(t, turn)
			want := append(append([]string{}, c.want...), "do the thing")
			// claude's stream-json decoder passes non-JSON lines through raw,
			// so the argv echo survives for every agent.
			if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
				t.Errorf("argv = %q, want %q", got, want)
			}
		})
	}
}

// TestRawAgentPassthrough pins the live feed for non-claude agents: every
// stdout line — including ones that happen to look like JSON — arrives as-is.
func TestRawAgentPassthrough(t *testing.T) {
	agent, _ := LookupAgent("codex")
	stub := writeAgentStub(t, `#!/bin/sh
echo "thinking about main.tf"
echo '{"type":"item.completed","weird":"codex json"}'
echo "edited variables.tf"
`)
	t.Setenv(agent.Env, stub)

	turn, err := StartTurn(context.Background(), t.TempDir(), agent, "p")
	if err != nil {
		t.Fatalf("StartTurn: %v", err)
	}
	got := collectLines(t, turn)
	want := []string{
		"thinking about main.tf",
		`{"type":"item.completed","weird":"codex json"}`,
		"edited variables.tf",
	}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("lines = %q, want raw passthrough %q", got, want)
	}
}

// TestAgentMissingBinary pins the error shape used by the workspace flash.
func TestAgentMissingBinary(t *testing.T) {
	agent, _ := LookupAgent("opencode")
	t.Setenv("PATH", t.TempDir()) // nothing resolvable
	t.Setenv(agent.Env, "")
	_, err := StartTurn(context.Background(), t.TempDir(), agent, "p")
	if err == nil {
		t.Fatal("StartTurn succeeded with no binary")
	}
	if !strings.Contains(err.Error(), "opencode not found on PATH") ||
		!strings.Contains(err.Error(), "TFAITUI_OPENCODE") {
		t.Errorf("error = %q, want the not-found + override hint", err)
	}
}

// writeAgentStub writes an executable script into a temp dir.
func writeAgentStub(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stub")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// collectLines drains a turn until Done (which must report success).
func collectLines(t *testing.T, turn *Turn) []string {
	t.Helper()
	var lines []string
	deadline := time.After(10 * time.Second)
	for {
		select {
		case ev, ok := <-turn.events:
			if !ok {
				t.Fatal("events closed without a Done event")
			}
			if ev.Done {
				if ev.Err != nil {
					t.Fatalf("Done.Err = %v", ev.Err)
				}
				return lines
			}
			lines = append(lines, ev.Line)
		case <-deadline:
			t.Fatal("timed out draining turn events")
		}
	}
}
