package assistant

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// writeStub writes a fake claude binary (a shell script) and points
// $TFAITUI_CLAUDE at it for the duration of the test.
func writeStub(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}
	t.Setenv("TFAITUI_CLAUDE", path)
	return path
}

// drainTurn pumps NextEvent until Done, returning the display lines and the
// final event. Every receive is bounded so a lifecycle bug (e.g. a missing
// pw.Close) fails the test instead of hanging it.
func drainTurn(t *testing.T, turn *Turn) ([]string, Event) {
	t.Helper()
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	var lines []string
	for {
		got := make(chan tea.Msg, 1)
		go func() { got <- turn.NextEvent()() }()
		select {
		case msg := <-got:
			tm, ok := msg.(TurnMsg)
			if !ok {
				t.Fatalf("NextEvent returned %T, want TurnMsg", msg)
			}
			if tm.Turn != turn {
				t.Fatalf("TurnMsg carries a different *Turn")
			}
			if tm.Event.Done {
				return lines, tm.Event
			}
			lines = append(lines, tm.Event.Line)
		case <-deadline.C:
			t.Fatalf("timed out waiting for turn events; lines so far: %q", lines)
		}
	}
}

// TestStartClaudeStreamsAndFinishes drives a realistic stream-json stub and
// checks the whole bridge: the contractual argv and cwd (echoed by the stub
// as raw passthrough lines), decoded display lines in order, junk-line
// passthrough, a clean Done, and the closed-channel NextEvent contract.
func TestStartClaudeStreamsAndFinishes(t *testing.T) {
	writeStub(t, `echo "ARGS $*"
pwd -P
cat <<'EOF'
{"type":"system","subtype":"init","session_id":"abc","tools":["Edit","Bash"]}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Editing main.tf to add the bucket."}]}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Edit","input":{"file_path":"/work/main.tf","old_string":"a","new_string":"b"}}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"ok"}]}}
this line is not json
{"type":"result","subtype":"success","is_error":false,"duration_ms":42,"result":"Added the bucket."}
EOF
`)
	workDir := t.TempDir()

	turn, err := StartClaude(context.Background(), workDir, "add a logging bucket")
	if err != nil {
		t.Fatalf("StartClaude: %v", err)
	}
	if turn.Prompt != "add a logging bucket" {
		t.Errorf("Turn.Prompt = %q", turn.Prompt)
	}

	lines, final := drainTurn(t, turn)
	want := []string{
		"ARGS -p --output-format stream-json --verbose --permission-mode acceptEdits add a logging bucket",
		mustEvalSymlinks(t, workDir),
		"Editing main.tf to add the bucket.",
		"» Edit main.tf",
		"this line is not json",
		"done",
	}
	if len(lines) != len(want) {
		t.Fatalf("got %d lines %q, want %d %q", len(lines), lines, len(want), want)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Errorf("line %d = %q, want %q", i, lines[i], want[i])
		}
	}
	if final.Err != nil {
		t.Errorf("Done.Err = %v, want nil", final.Err)
	}

	// Closed channel: a stale re-arm must yield a nil msg, not block.
	if msg := turn.NextEvent()(); msg != nil {
		t.Errorf("NextEvent after close returned %v, want nil", msg)
	}
}

// mustEvalSymlinks resolves dir the way the child's `pwd -P` reports it
// (macOS t.TempDir lives behind a /var -> /private/var symlink).
func mustEvalSymlinks(t *testing.T, dir string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", dir, err)
	}
	return resolved
}

func TestStartClaudeNonzeroExit(t *testing.T) {
	writeStub(t, `echo '{"type":"assistant","message":{"content":[{"type":"text","text":"about to fail"}]}}'
echo 'claude: fatal: something exploded'
exit 3
`)
	turn, err := StartClaude(context.Background(), t.TempDir(), "x")
	if err != nil {
		t.Fatalf("StartClaude: %v", err)
	}
	lines, final := drainTurn(t, turn)
	if final.Err == nil {
		t.Fatalf("Done.Err = nil, want the exit error")
	}
	if !strings.Contains(final.Err.Error(), "exit status 3") {
		t.Errorf("Done.Err = %v, want it to mention exit status 3", final.Err)
	}
	// The rolling tail gives the error message context.
	if !strings.Contains(final.Err.Error(), "something exploded") {
		t.Errorf("Done.Err = %v, want it to carry the output tail", final.Err)
	}
	if len(lines) != 2 || lines[1] != "claude: fatal: something exploded" {
		t.Errorf("lines = %q, want the streamed output before the failure", lines)
	}
}

// TestStartClaudeResultError checks that the stream's own error result wins
// over the bare exit status: the human-readable message is the Done error.
func TestStartClaudeResultError(t *testing.T) {
	writeStub(t, `cat <<'EOF'
{"type":"assistant","message":{"content":[{"type":"text","text":"trying"}]}}
{"type":"result","subtype":"error_during_execution","is_error":true,"result":"credentials expired - run aws sso login"}
EOF
exit 1
`)
	turn, err := StartClaude(context.Background(), t.TempDir(), "x")
	if err != nil {
		t.Fatalf("StartClaude: %v", err)
	}
	lines, final := drainTurn(t, turn)
	if final.Err == nil || final.Err.Error() != "credentials expired - run aws sso login" {
		t.Fatalf("Done.Err = %v, want the result event's message", final.Err)
	}
	wantLines := []string{"trying", "credentials expired - run aws sso login"}
	if len(lines) != len(wantLines) || lines[0] != wantLines[0] || lines[1] != wantLines[1] {
		t.Errorf("lines = %q, want %q", lines, wantLines)
	}
}

// TestStartClaudeHugeLine checks the 10MB scanner buffer: a single
// stream-json event carrying megabytes of text must survive intact.
func TestStartClaudeHugeLine(t *testing.T) {
	long := strings.Repeat("x", 2*1024*1024)
	data := fmt.Sprintf(`{"type":"assistant","message":{"content":[{"type":"text","text":"%s"}]}}`+"\n"+
		`{"type":"result","subtype":"success","is_error":false,"result":"ok"}`+"\n", long)
	dataPath := filepath.Join(t.TempDir(), "stream.jsonl")
	if err := os.WriteFile(dataPath, []byte(data), 0o644); err != nil {
		t.Fatalf("write stream fixture: %v", err)
	}
	writeStub(t, "cat "+dataPath+"\n")

	turn, err := StartClaude(context.Background(), t.TempDir(), "x")
	if err != nil {
		t.Fatalf("StartClaude: %v", err)
	}
	lines, final := drainTurn(t, turn)
	if final.Err != nil {
		t.Fatalf("Done.Err = %v, want nil", final.Err)
	}
	if len(lines) != 2 || len(lines[0]) != len(long) || lines[1] != "done" {
		t.Fatalf("got %d lines (first %d bytes, last %q), want the huge text then done",
			len(lines), len(lines[0]), lines[len(lines)-1])
	}
}

// TestStartClaudeOverlongLineFailsDone checks the truncated-stream path: a
// single line beyond the scanner cap stops the pump early, and even with a
// zero child exit the Done event must carry the scanner error, not success.
func TestStartClaudeOverlongLineFailsDone(t *testing.T) {
	// Exceed the cap by well under a pipe buffer so the stub finishes writing
	// (and exits 0) before the reader stops; `|| true` keeps the exit at 0
	// even if cat is stopped by a SIGPIPE first.
	long := strings.Repeat("x", lineBufferMax+1024)
	dataPath := filepath.Join(t.TempDir(), "stream.jsonl")
	if err := os.WriteFile(dataPath, []byte(long+"\n"), 0o644); err != nil {
		t.Fatalf("write stream fixture: %v", err)
	}
	writeStub(t, "cat "+dataPath+" || true\n")

	turn, err := StartClaude(context.Background(), t.TempDir(), "x")
	if err != nil {
		t.Fatalf("StartClaude: %v", err)
	}
	_, final := drainTurn(t, turn)
	if final.Err == nil {
		t.Fatalf("Done.Err = nil, want the scanner error for a truncated stream")
	}
	if !strings.Contains(final.Err.Error(), "token too long") {
		t.Errorf("Done.Err = %v, want it to carry bufio's token-too-long error", final.Err)
	}
}

func TestStartClaudeNoBinary(t *testing.T) {
	t.Setenv("TFAITUI_CLAUDE", "")
	t.Setenv("PATH", t.TempDir()) // an empty dir: no claude anywhere
	if _, err := StartClaude(context.Background(), t.TempDir(), "x"); err == nil {
		t.Fatalf("StartClaude found a claude binary with an empty PATH")
	}
}

func TestStartClaudeMissingOverride(t *testing.T) {
	t.Setenv("TFAITUI_CLAUDE", filepath.Join(t.TempDir(), "does-not-exist"))
	if _, err := StartClaude(context.Background(), t.TempDir(), "x"); err == nil {
		t.Fatalf("StartClaude started a nonexistent $TFAITUI_CLAUDE binary")
	}
}
