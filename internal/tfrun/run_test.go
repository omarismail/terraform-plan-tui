package tfrun

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// stubTerraform installs a shell script as the terraform binary for this test.
func stubTerraform(t *testing.T, body string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "terraform")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}
	t.Setenv("TFAITUI_TERRAFORM", path)
}

// nextMsg receives one NextEvent result with a deadline.
func nextMsg(t *testing.T, r *Run, timeout time.Duration) EventMsg {
	t.Helper()
	msgs := make(chan interface{}, 1)
	go func() { msgs <- r.NextEvent()() }()
	select {
	case msg := <-msgs:
		if msg == nil {
			t.Fatalf("event channel closed while an event was expected")
		}
		return msg.(EventMsg)
	case <-time.After(timeout):
		t.Fatalf("no event within %v", timeout)
		return EventMsg{}
	}
}

// drainRun consumes events via NextEvent until the channel closes (the nil-msg
// path), enforcing an overall deadline.
func drainRun(t *testing.T, r *Run, timeout time.Duration) []EventMsg {
	t.Helper()
	done := make(chan []EventMsg, 1)
	go func() {
		var msgs []EventMsg
		for {
			msg := r.NextEvent()()
			if msg == nil {
				done <- msgs
				return
			}
			msgs = append(msgs, msg.(EventMsg))
		}
	}()
	select {
	case msgs := <-done:
		return msgs
	case <-time.After(timeout):
		t.Fatalf("run did not complete within %v", timeout)
		return nil
	}
}

// lines extracts the non-Done output lines, asserting Done is last and only last.
func lines(t *testing.T, msgs []EventMsg) []string {
	t.Helper()
	if len(msgs) == 0 {
		t.Fatal("no events received")
	}
	var out []string
	for i, m := range msgs {
		if m.Event.Done != (i == len(msgs)-1) {
			t.Fatalf("event %d Done = %v; Done must be exactly the final event", i, m.Event.Done)
		}
		if !m.Event.Done {
			out = append(out, m.Event.Line)
		}
	}
	return out
}

func TestRunStreamsLinesInOrder(t *testing.T) {
	stubTerraform(t, "echo one\necho two 1>&2\necho three")

	r, err := Start(context.Background(), t.TempDir(), KindValidate, "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	msgs := drainRun(t, r, 10*time.Second)

	// stdout and stderr share one pipe, so write order is preserved.
	want := []string{"one", "two", "three"}
	if got := lines(t, msgs); !reflect.DeepEqual(got, want) {
		t.Errorf("lines = %v, want %v", got, want)
	}
	last := msgs[len(msgs)-1]
	if last.Event.Err != nil {
		t.Errorf("Done.Err = %v, want nil for exit 0", last.Event.Err)
	}
	if msgs[0].Run != r {
		t.Errorf("EventMsg.Run = %p, want the started run %p", msgs[0].Run, r)
	}
}

func TestRunArgsAndEnv(t *testing.T) {
	cases := []struct {
		kind     Kind
		planFile string
		wantArgv string
	}{
		{KindValidate, "", "argv=validate -no-color"},
		{KindPlan, "out.tfplan", "argv=plan -input=false -no-color -out=out.tfplan"},
		{KindApply, "out.tfplan", "argv=apply -input=false -no-color out.tfplan"},
	}
	for _, tc := range cases {
		t.Run(string(tc.kind), func(t *testing.T) {
			stubTerraform(t, `echo "argv=$*"`+"\n"+`echo "auto=$TF_IN_AUTOMATION"`)

			r, err := Start(context.Background(), t.TempDir(), tc.kind, tc.planFile)
			if err != nil {
				t.Fatalf("Start: %v", err)
			}
			want := []string{tc.wantArgv, "auto=1"}
			if got := lines(t, drainRun(t, r, 10*time.Second)); !reflect.DeepEqual(got, want) {
				t.Errorf("lines = %v, want %v", got, want)
			}
		})
	}
}

func TestRunNonzeroExitIncludesTail(t *testing.T) {
	stubTerraform(t, `i=1
while [ "$i" -le 30 ]; do
  printf 'line-%02d\n' "$i"
  i=$((i+1))
done
exit 3`)

	r, err := Start(context.Background(), t.TempDir(), KindPlan, "out.tfplan")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	msgs := drainRun(t, r, 10*time.Second)
	last := msgs[len(msgs)-1]
	if !last.Event.Done || last.Event.Err == nil {
		t.Fatalf("final event = %+v, want Done with non-nil Err", last.Event)
	}
	got := last.Event.Err.Error()
	if !strings.Contains(got, "exit status 3") {
		t.Errorf("Err = %q, want it to mention exit status 3", got)
	}
	// The tail keeps only the last 20 lines: 11..30.
	for _, want := range []string{"line-11", "line-30"} {
		if !strings.Contains(got, want) {
			t.Errorf("Err = %q, want it to include %s", got, want)
		}
	}
	if strings.Contains(got, "line-10") {
		t.Errorf("Err = %q, want line-10 truncated from the tail", got)
	}
}

func TestRunContextCancel(t *testing.T) {
	// The stub handles SIGINT like real terraform does. A bare foreground
	// `sleep 30` would race: bash defers a SIGINT that lands while it is
	// forking the child, and a sleep that missed the signal then holds the
	// output pipe open. Backgrounding it (fds nulled) plus a trapped `wait`
	// makes the shell exit promptly no matter when the signal arrives.
	stubTerraform(t, `trap 'exit 130' INT
echo started
sleep 30 >/dev/null 2>&1 &
wait $!`)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, err := Start(ctx, t.TempDir(), KindApply, "out.tfplan")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if first := nextMsg(t, r, 5*time.Second); first.Event.Line != "started" {
		t.Fatalf("first event = %+v, want Line %q", first.Event, "started")
	}
	cancel()

	// SIGINT to the process group must end the run long before sleep's 30s.
	msgs := drainRun(t, r, 15*time.Second)
	last := msgs[len(msgs)-1]
	if !last.Event.Done || last.Event.Err == nil {
		t.Fatalf("final event = %+v, want Done with non-nil Err after cancel", last.Event)
	}
}

func TestNextEventAfterCompletionReturnsNil(t *testing.T) {
	stubTerraform(t, "echo done")

	r, err := Start(context.Background(), t.TempDir(), KindValidate, "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	drainRun(t, r, 10*time.Second)

	if msg := r.NextEvent()(); msg != nil {
		t.Errorf("NextEvent on a completed run = %#v, want nil msg", msg)
	}
}

func TestStartUnknownKind(t *testing.T) {
	stubTerraform(t, "echo unreachable")

	if _, err := Start(context.Background(), t.TempDir(), Kind("destroy"), ""); err == nil {
		t.Fatal("Start with unknown kind succeeded, want error")
	}
}

func TestStartMissingBinary(t *testing.T) {
	t.Setenv("TFAITUI_TERRAFORM", filepath.Join(t.TempDir(), "no-such-binary"))

	if _, err := Start(context.Background(), t.TempDir(), KindValidate, ""); err == nil {
		t.Fatal("Start with a missing binary succeeded, want error")
	}
}

func TestShowStateJSON(t *testing.T) {
	stubTerraform(t, `echo "argv=$*"`)

	out, err := ShowStateJSON(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("ShowStateJSON: %v", err)
	}
	if got, want := string(out), "argv=show -json\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

func TestShowPlanJSON(t *testing.T) {
	stubTerraform(t, `echo "argv=$*"`)

	out, err := ShowPlanJSON(context.Background(), t.TempDir(), "out.tfplan")
	if err != nil {
		t.Fatalf("ShowPlanJSON: %v", err)
	}
	if got, want := string(out), "argv=show -json out.tfplan\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

func TestShowStateJSONErrorIncludesStderr(t *testing.T) {
	stubTerraform(t, `echo "no state file" 1>&2
exit 1`)

	_, err := ShowStateJSON(context.Background(), t.TempDir())
	if err == nil {
		t.Fatal("ShowStateJSON succeeded, want error")
	}
	if !strings.Contains(err.Error(), "no state file") {
		t.Errorf("err = %q, want it to include the stderr text", err)
	}
}
