package assistant

// claude.go answers: how does one prompt become a running headless
// coding-agent turn? Subprocess lifecycle only — the agent registry lives in
// agents.go, stream-json decoding in decode.go.

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Event is one unit of turn progress.
type Event struct {
	Line string // one display line (Done == false)
	Done bool
	Err  error // non-nil only when Done; Done && Err == nil => success
}

// TurnMsg delivers one Event of a Turn to the Bubble Tea program.
type TurnMsg struct {
	Turn  *Turn
	Event Event
}

// Turn is one running headless coding-agent invocation.
type Turn struct {
	Agent  CodingAgent
	Prompt string
	events chan Event
}

// lineBufferMax sizes the scanner buffer: a single stream-json event can
// carry entire file contents, so a plain-text-sized buffer is not enough.
const lineBufferMax = 10 * 1024 * 1024

// tailLines is how many display lines are kept for the Done error message.
const tailLines = 20

// StartClaude launches the default agent (claude); see StartTurn.
func StartClaude(ctx context.Context, dir, prompt string) (*Turn, error) {
	return StartTurn(ctx, dir, DefaultAgent(), prompt)
}

// StartTurn launches one coding agent headless with cwd dir, using the
// agent's own argv (see agents.go). agent.Env overrides the binary; otherwise
// the agent's name must resolve on PATH, and StartTurn errors when neither
// does. Output streams as Events — decoded stream-json for claude, raw lines
// for everything else.
func StartTurn(ctx context.Context, dir string, agent CodingAgent, prompt string) (*Turn, error) {
	bin := os.Getenv(agent.Env)
	if bin == "" {
		path, err := exec.LookPath(agent.Name)
		if err != nil {
			return nil, fmt.Errorf("%s not found on PATH (set %s to override): %w", agent.Name, agent.Env, err)
		}
		bin = path
	}

	cmd := exec.CommandContext(ctx, bin, agent.argv(prompt)...)
	cmd.Dir = dir

	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("%s pipe: %w", agent.Name, err)
	}
	cmd.Stdout, cmd.Stderr = pw, pw // interleaved, in order

	// SIGINT to the whole process group — not SIGKILL — so the agent can shut
	// down its own subprocesses cleanly; WaitDelay escalates if it lingers.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT) }
	cmd.WaitDelay = 10 * time.Second

	if err := cmd.Start(); err != nil {
		pr.Close()
		pw.Close()
		return nil, fmt.Errorf("start %s: %w", agent.Name, err)
	}
	// The child holds its own copy of the write end; the parent's copy must
	// close now or the scanner never sees EOF and Done never fires.
	pw.Close()

	t := &Turn{Agent: agent, Prompt: prompt, events: make(chan Event, 64)}
	go t.pump(pr, cmd)
	return t, nil
}

// pump streams the child's decoded output as Events and finishes with exactly
// one Done event before closing the channel.
func (t *Turn) pump(pr *os.File, cmd *exec.Cmd) {
	var (
		tail    []string // last display lines, context for the exit error
		turnErr error    // error reported by the stream's own result event
	)
	sc := bufio.NewScanner(pr)
	sc.Buffer(make([]byte, 64*1024), lineBufferMax)
	for sc.Scan() {
		var lines []string
		if t.Agent.decodeJSON {
			d := decodeLine(sc.Bytes())
			if d.Err != nil {
				turnErr = d.Err
			}
			lines = d.Lines
		} else {
			lines = []string{sc.Text()} // live feed as the agent prints it
		}
		for _, line := range lines {
			tail = append(tail, line)
			if len(tail) > tailLines {
				tail = tail[1:]
			}
			t.events <- Event{Line: line}
		}
	}
	// EOF or scanner error (e.g. a line beyond the buffer cap): either way
	// the stream is over — reap the child and report.
	pr.Close()
	waitErr := cmd.Wait()
	if waitErr == nil {
		// A truncated stream must not report success even when the child
		// exited zero (the same fold as tfrun).
		waitErr = sc.Err()
	}
	t.events <- Event{Done: true, Err: doneError(t.Agent.Name, turnErr, waitErr, tail)}
	close(t.events)
}

// doneError picks the Done event's error. The stream's own result error is
// the human-readable one and wins; otherwise a nonzero exit is wrapped with
// the last display lines for context.
func doneError(agent string, turnErr, waitErr error, tail []string) error {
	if turnErr != nil {
		return turnErr
	}
	if waitErr == nil {
		return nil
	}
	if len(tail) == 0 {
		return fmt.Errorf("%s: %w", agent, waitErr)
	}
	return fmt.Errorf("%s: %w\n%s", agent, waitErr, strings.Join(tail, "\n"))
}

// NextEvent returns a tea.Cmd that delivers the next Event as a TurnMsg.
// After the channel closes (post-Done) it returns a nil msg, so a stale
// re-arm never leaks a goroutine.
func (t *Turn) NextEvent() tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-t.events
		if !ok {
			return nil
		}
		return TurnMsg{Turn: t, Event: ev}
	}
}
