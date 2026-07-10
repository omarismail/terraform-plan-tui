package tfwatch

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const (
	// testDebounce is comfortably above OS event-delivery jitter so bursts
	// coalesce deterministically, while keeping tests fast.
	testDebounce = 200 * time.Millisecond
	testTimeout  = 5 * time.Second
)

func newTestWatcher(t *testing.T, dir string) *Watcher {
	t.Helper()
	w, err := New(dir, testDebounce)
	if err != nil {
		t.Fatalf("New(%s): %v", dir, err)
	}
	t.Cleanup(func() { w.Close() })
	return w
}

// nextEvent receives one batched event with a deadline; ok=false means the
// channel closed (the nil-msg path).
func nextEvent(t *testing.T, w *Watcher) (Event, bool) {
	t.Helper()
	msgs := make(chan tea.Msg, 1)
	go func() { msgs <- w.NextEvent()() }()
	select {
	case msg := <-msgs:
		if msg == nil {
			return Event{}, false
		}
		return msg.(ChangedMsg).Event, true
	case <-time.After(testTimeout):
		t.Fatalf("timed out waiting for a watcher event")
		return Event{}, false
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestSingleChangeBatches(t *testing.T) {
	dir := t.TempDir()
	w := newTestWatcher(t, dir)

	writeFile(t, filepath.Join(dir, "main.tf"), `resource "null_resource" "a" {}`)

	ev, ok := nextEvent(t, w)
	if !ok {
		t.Fatal("event channel closed unexpectedly")
	}
	if want := []string{"main.tf"}; !reflect.DeepEqual(ev.Paths, want) {
		t.Errorf("Paths = %v, want %v", ev.Paths, want)
	}
}

func TestIgnoresNonTerraformFiles(t *testing.T) {
	dir := t.TempDir()
	w := newTestWatcher(t, dir)

	// Non-matching files never start the debounce window, so the next batch
	// contains only the .tf change even though all three land within it.
	writeFile(t, filepath.Join(dir, "README.md"), "# docs")
	writeFile(t, filepath.Join(dir, "notes.txt"), "scratch")
	writeFile(t, filepath.Join(dir, "main.tf"), "locals {}")

	ev, ok := nextEvent(t, w)
	if !ok {
		t.Fatal("event channel closed unexpectedly")
	}
	if want := []string{"main.tf"}; !reflect.DeepEqual(ev.Paths, want) {
		t.Errorf("Paths = %v, want %v", ev.Paths, want)
	}
}

func TestBurstCoalescesAndDedupes(t *testing.T) {
	dir := t.TempDir()
	w := newTestWatcher(t, dir)

	writeFile(t, filepath.Join(dir, "b.tf"), "locals {}")
	writeFile(t, filepath.Join(dir, "a.tf"), "locals {}")
	writeFile(t, filepath.Join(dir, "c.tfvars"), "x = 1")
	writeFile(t, filepath.Join(dir, "a.tf"), "locals { y = 2 }")

	ev, ok := nextEvent(t, w)
	if !ok {
		t.Fatal("event channel closed unexpectedly")
	}
	if want := []string{"a.tf", "b.tf", "c.tfvars"}; !reflect.DeepEqual(ev.Paths, want) {
		t.Errorf("Paths = %v, want %v (sorted, deduped)", ev.Paths, want)
	}
}

func TestIrrelevantChurnDoesNotStarveBatch(t *testing.T) {
	dir := t.TempDir()
	w := newTestWatcher(t, dir)

	writeFile(t, filepath.Join(dir, "main.tf"), "locals {}")

	// Keep irrelevant events arriving faster than the debounce window for the
	// whole test: they must not restart it, or the pending .tf batch would be
	// starved until the churn stops.
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			case <-time.After(testDebounce / 4):
				os.WriteFile(filepath.Join(dir, "noise.md"), []byte("x"), 0o644)
			}
		}
	}()
	defer func() { close(stop); <-done }()

	ev, ok := nextEvent(t, w)
	if !ok {
		t.Fatal("event channel closed unexpectedly")
	}
	if want := []string{"main.tf"}; !reflect.DeepEqual(ev.Paths, want) {
		t.Errorf("Paths = %v, want %v", ev.Paths, want)
	}
}

func TestNewSubdirFilesReported(t *testing.T) {
	dir := t.TempDir()
	w := newTestWatcher(t, dir)

	sub := filepath.Join(dir, "modules")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// Written immediately after mkdir: either the fresh watch reports it, or
	// the recursive rescan synthesizes it — both must yield the same batch.
	writeFile(t, filepath.Join(sub, "network.tf"), "locals {}")

	ev, ok := nextEvent(t, w)
	if !ok {
		t.Fatal("event channel closed unexpectedly")
	}
	if want := []string{filepath.Join("modules", "network.tf")}; !reflect.DeepEqual(ev.Paths, want) {
		t.Errorf("Paths = %v, want %v", ev.Paths, want)
	}
}

func TestRenameSwapReported(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "main.tf")
	writeFile(t, target, "locals {}")
	w := newTestWatcher(t, dir)

	// vim/atomic-save shape: write a temp sibling, rename it over the target.
	tmp := filepath.Join(dir, "main.tf.new")
	writeFile(t, tmp, "locals { x = 1 }")
	if err := os.Rename(tmp, target); err != nil {
		t.Fatalf("rename: %v", err)
	}

	ev, ok := nextEvent(t, w)
	if !ok {
		t.Fatal("event channel closed unexpectedly")
	}
	if want := []string{"main.tf"}; !reflect.DeepEqual(ev.Paths, want) {
		t.Errorf("Paths = %v, want %v (temp name filtered)", ev.Paths, want)
	}
}

func TestCloseUnblocksNextEvent(t *testing.T) {
	dir := t.TempDir()
	w := newTestWatcher(t, dir)

	msgs := make(chan tea.Msg, 1)
	go func() { msgs <- w.NextEvent()() }()

	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	select {
	case msg := <-msgs:
		if msg != nil {
			t.Errorf("NextEvent after Close = %#v, want nil msg", msg)
		}
	case <-time.After(testTimeout):
		t.Fatal("NextEvent still blocked after Close")
	}
	// Cmds armed after Close return nil immediately.
	if msg := w.NextEvent()(); msg != nil {
		t.Errorf("NextEvent on a closed watcher = %#v, want nil msg", msg)
	}
}

func TestDefaultDebounceApplied(t *testing.T) {
	w, err := New(t.TempDir(), 0)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer w.Close()
	if w.debounce != DefaultDebounce {
		t.Errorf("debounce = %v, want %v", w.debounce, DefaultDebounce)
	}
}
