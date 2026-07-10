// Package tfwatch delivers debounced batches of Terraform file changes
// (*.tf, *.tfvars) under a directory tree to a Bubble Tea program.
package tfwatch

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/fsnotify/fsnotify"
)

// Event is one debounced batch of Terraform file changes. Paths are relative
// to the watched dir, sorted, and deduped.
type Event struct{ Paths []string }

// ChangedMsg delivers one Event to the Bubble Tea program. The UI re-arms
// NextEvent after each ChangedMsg.
type ChangedMsg struct{ Event Event }

// DefaultDebounce is the batching window applied when New receives a
// non-positive debounce.
const DefaultDebounce = 250 * time.Millisecond

// Watcher watches a Terraform directory tree and coalesces bursts of file
// changes into batched events.
type Watcher struct {
	dir      string
	debounce time.Duration
	fs       *fsnotify.Watcher
	events   chan Event
	closed   chan struct{}
	once     sync.Once
}

// New watches dir and its subdirectories (excluding .terraform*, .git, and
// other hidden directories) for writes/creates/removes/renames of *.tf and
// *.tfvars files, coalescing bursts with debounce (DefaultDebounce when <= 0).
func New(dir string, debounce time.Duration) (*Watcher, error) {
	if debounce <= 0 {
		debounce = DefaultDebounce
	}
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	w := &Watcher{
		dir:      dir,
		debounce: debounce,
		fs:       fsw,
		events:   make(chan Event, 16),
		closed:   make(chan struct{}),
	}
	if err := w.watchTree(dir, nil); err != nil {
		fsw.Close()
		return nil, fmt.Errorf("watch %s: %w", dir, err)
	}
	go w.loop()
	return w, nil
}

// Close stops the watcher and closes the event channel, so pending NextEvent
// cmds return nil msgs rather than leaking goroutines. Safe to call twice.
func (w *Watcher) Close() error {
	var err error
	w.once.Do(func() {
		close(w.closed)
		err = w.fs.Close()
	})
	return err
}

// NextEvent returns a tea.Cmd that receives the next batched Event. After
// Close the channel is closed and the cmd yields a nil msg (a no-op for
// Bubble Tea) — the same contract as tfrun.NextEvent.
func (w *Watcher) NextEvent() tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-w.events
		if !ok {
			return nil
		}
		return ChangedMsg{Event: ev}
	}
}

// loop turns raw fsnotify events into debounced batches. It is the only
// goroutine that sends on or closes w.events.
func (w *Watcher) loop() {
	defer close(w.events)
	fsEvents := w.fs.Events
	fsErrors := w.fs.Errors
	pending := map[string]struct{}{}
	var timer *time.Timer
	var timerC <-chan time.Time
	for {
		select {
		case ev, ok := <-fsEvents:
			if !ok {
				return
			}
			collected := w.collect(ev)
			for _, rel := range collected {
				pending[rel] = struct{}{}
			}
			if len(collected) > 0 {
				// Restart the window only when this event contributed relevant
				// paths, so a burst lands in one batch but irrelevant churn
				// (chmod noise, non-Terraform files) cannot starve a pending
				// batch indefinitely.
				if timer == nil {
					timer = time.NewTimer(w.debounce)
				} else {
					timer.Reset(w.debounce)
				}
				timerC = timer.C
			}
		case <-timerC:
			timerC = nil
			batch := make([]string, 0, len(pending))
			for p := range pending {
				batch = append(batch, p)
			}
			sort.Strings(batch)
			pending = map[string]struct{}{}
			select {
			case w.events <- Event{Paths: batch}:
			case <-w.closed: // consumer gone; don't block shutdown on a full channel
				return
			}
		case _, ok := <-fsErrors:
			if !ok {
				fsErrors = nil // closed channel must not spin the loop
			}
			// fsnotify errors are advisory; keep watching.
		case <-w.closed:
			return
		}
	}
}

// collect maps one raw fsnotify event to zero or more dir-relative Terraform
// file paths, wiring up watches for newly created directories as a side effect.
func (w *Watcher) collect(ev fsnotify.Event) []string {
	if !ev.Has(fsnotify.Create) && !ev.Has(fsnotify.Write) &&
		!ev.Has(fsnotify.Remove) && !ev.Has(fsnotify.Rename) {
		return nil // Chmod-only noise
	}
	if ev.Has(fsnotify.Create) {
		if fi, err := os.Stat(ev.Name); err == nil && fi.IsDir() {
			if hiddenName(filepath.Base(ev.Name)) {
				return nil
			}
			// fsnotify has no native recursion: watch the new tree, and
			// synthesize changes for files written before the watch existed.
			var synth []string
			_ = w.watchTree(ev.Name, &synth)
			return synth
		}
	}
	if !isTerraformFile(ev.Name) {
		return nil
	}
	rel, err := filepath.Rel(w.dir, ev.Name)
	if err != nil {
		return nil
	}
	return []string{rel}
}

// watchTree registers watches for root and every directory below it, skipping
// hidden directories (.git, .terraform*, editor state). When synth is non-nil,
// *.tf/*.tfvars files encountered are appended dir-relative — used to recover
// files created inside a brand-new directory before its watch existed. Only
// failures on root itself are errors; nested races with deletes are expected.
func (w *Watcher) watchTree(root string, synth *[]string) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == root {
				return err
			}
			return nil
		}
		if d.IsDir() {
			if path != root && hiddenName(d.Name()) {
				return filepath.SkipDir
			}
			if err := w.fs.Add(path); err != nil && path == root {
				return err
			}
			return nil
		}
		if synth != nil && isTerraformFile(path) {
			if rel, err := filepath.Rel(w.dir, path); err == nil {
				*synth = append(*synth, rel)
			}
		}
		return nil
	})
}

// hiddenName reports whether a directory basename is excluded from watching;
// the leading-dot rule covers .git, .terraform*, and editor metadata dirs.
func hiddenName(name string) bool {
	return strings.HasPrefix(name, ".")
}

// isTerraformFile reports whether path names a *.tf or *.tfvars file. Dotted
// basenames are excluded (editor swap/backup files like .main.tf.swp siblings).
func isTerraformFile(path string) bool {
	base := filepath.Base(path)
	if strings.HasPrefix(base, ".") {
		return false
	}
	ext := filepath.Ext(base)
	return ext == ".tf" || ext == ".tfvars"
}
