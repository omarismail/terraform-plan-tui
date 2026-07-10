// Package tfrun starts terraform subprocesses (validate, plan, apply) and
// streams their combined stdout+stderr to a Bubble Tea program, one line per
// event, followed by a single terminal Done event.
package tfrun

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// Event is one unit of subprocess progress: a single output line
// (Done == false) or the terminal completion event. Err is non-nil only when
// Done; Done with a nil Err means exit status 0.
type Event struct {
	Line string
	Done bool
	Err  error
}

// Run is one in-flight terraform subprocess. Consume its progress with
// NextEvent; the final event has Done set and the channel closes after it.
type Run struct {
	Kind Kind
	Dir  string

	cmd    *exec.Cmd
	events chan Event
}

// tailLines bounds the rolling output tail attached to failure errors.
const tailLines = 20

// maxLineBytes raises the scanner limit: terraform can emit very long single
// lines (JSON blobs, deep module paths) that exceed bufio's 64KB default.
const maxLineBytes = 1 << 20

// waitDelay bounds how long a canceled subprocess may ignore SIGINT before
// it is escalated to SIGKILL.
const waitDelay = 10 * time.Second

// Start launches `terraform <kind>` in dir with TF_IN_AUTOMATION=1 and begins
// streaming its interleaved stdout+stderr on the run's event channel. planFile
// feeds plan's -out flag and apply's positional argument; validate ignores it.
// The binary is $TFAITUI_TERRAFORM when set, else "terraform" on PATH.
// Canceling ctx sends SIGINT to the whole process group — not SIGKILL — so
// terraform can release the state lock and persist partial state.
func Start(ctx context.Context, dir string, kind Kind, planFile string) (*Run, error) {
	argv, err := commandArgs(kind, planFile)
	if err != nil {
		return nil, err
	}
	// One shared pipe keeps stdout and stderr interleaved in write order,
	// exactly as a terminal would show them.
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, binary(), argv...)
	cmd.Dir = dir
	cmd.Env = commandEnv()
	cmd.Stdout = pw
	cmd.Stderr = pw
	// Own process group so cancellation reaches terraform's children too;
	// WaitDelay escalates to SIGKILL if SIGINT is ignored.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT) }
	cmd.WaitDelay = waitDelay
	if err := cmd.Start(); err != nil {
		pw.Close()
		pr.Close()
		return nil, fmt.Errorf("start terraform %s: %w", kind, err)
	}
	// The child holds its own copy of the write end; keeping the parent's
	// open would starve the scanner of EOF and Done would never fire.
	pw.Close()
	r := &Run{Kind: kind, Dir: dir, cmd: cmd, events: make(chan Event, 64)}
	go r.stream(pr)
	return r, nil
}

// stream scans subprocess output into events, then reaps the process and
// emits the terminal Done event before closing the channel.
func (r *Run) stream(pr *os.File) {
	sc := bufio.NewScanner(pr)
	sc.Buffer(make([]byte, 64*1024), maxLineBytes)
	var tail []string
	for sc.Scan() {
		line := sc.Text()
		tail = appendTail(tail, line)
		r.events <- Event{Line: line}
	}
	// EOF or scanner error (e.g. a line beyond maxLineBytes): either way the
	// stream is over — release the read end so Wait cannot block on the pipe.
	pr.Close()
	err := r.cmd.Wait()
	if err == nil {
		err = sc.Err()
	}
	r.events <- Event{Done: true, Err: wrapRunError(r.Kind, err, tail)}
	close(r.events)
}

// appendTail keeps the rolling last tailLines lines for error reporting.
func appendTail(tail []string, line string) []string {
	tail = append(tail, line)
	if len(tail) > tailLines {
		tail = tail[1:]
	}
	return tail
}

// wrapRunError attaches the output tail to a subprocess failure so the error
// alone explains what went wrong; a nil err (exit 0) passes through unchanged.
func wrapRunError(kind Kind, err error, tail []string) error {
	if err == nil {
		return nil
	}
	if len(tail) == 0 {
		return fmt.Errorf("terraform %s: %w", kind, err)
	}
	return fmt.Errorf("terraform %s: %w\n%s", kind, err, strings.Join(tail, "\n"))
}
