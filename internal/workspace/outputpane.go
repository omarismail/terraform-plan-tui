package workspace

import "strings"

// The output pane is the read-only log tail docked above the status bar while a
// terraform run or claude turn streams, and the surface slash-command
// placeholders print on. It is not a tab: the root sizes and renders it inline.

// outputStatus tracks whether the current producer is still running, finished
// cleanly, or failed — which decides the title suffix and whether esc dismisses.
type outputStatus int

const (
	outRunning outputStatus = iota
	outDone
	outFailed
)

// outputKeep is how many trailing lines the pane retains. Only a screenful
// ever renders, and capping the tail keeps a long apply from growing memory
// without bound.
const outputKeep = 1000

// outputPane holds the current producer's title, streamed tail, and status.
type outputPane struct {
	open   bool
	title  string
	lines  []string
	status outputStatus

	w, h   int // h includes the 1-line title row
	styles styles
}

// start (re)opens the pane for a new producer, clearing any previous output.
func (o *outputPane) start(title string, status outputStatus) {
	o.open = true
	o.title = title
	o.status = status
	o.lines = nil
}

// show opens the pane with a fixed block of lines (slash-command placeholders).
func (o *outputPane) show(title string, lines []string) {
	o.open = true
	o.title = title
	o.status = outDone
	o.lines = lines
}

// append adds one streamed line to the tail, dropping old lines beyond the cap
// (compacted only once the slice doubles the cap, so the copy is amortized).
func (o *outputPane) append(line string) {
	o.lines = append(o.lines, line)
	if len(o.lines) >= 2*outputKeep {
		n := copy(o.lines, o.lines[len(o.lines)-outputKeep:])
		o.lines = o.lines[:n]
	}
}

// dismissable reports whether esc should close the pane (finished producers
// only — a running pane must stay so its output keeps flowing).
func (o *outputPane) dismissable() bool {
	return o.open && o.status != outRunning
}

// SetSize fixes the render size; h includes the title row.
func (o *outputPane) SetSize(w, h int) { o.w, o.h = w, h }

// View renders the title row plus the last lines that fit, each clipped to
// width (no wrapping — a wrapped line would corrupt Bubble Tea's repaint math).
// spin is the current spinner frame, shown only while running.
func (o *outputPane) View(spin string) string {
	if o.h < 1 {
		return ""
	}
	title := o.styles.title.Render(o.titleRow(spin))
	bodyH := o.h - 1
	if bodyH < 0 {
		bodyH = 0
	}
	tail := o.lines
	if len(tail) > bodyH {
		tail = tail[len(tail)-bodyH:]
	}
	rows := make([]string, len(tail))
	for i, l := range tail {
		rows[i] = clipANSI(l, o.w)
	}
	return padANSI(title, o.w) + "\n" + padLines(rows, bodyH, o.w)
}

// titleRow builds the unpadded title, e.g.
// "── terraform plan ── (running ⣟)" / "── /doctor ── (done — esc to dismiss)".
func (o *outputPane) titleRow(spin string) string {
	var status string
	switch o.status {
	case outRunning:
		status = "running " + spin
	case outFailed:
		status = "failed — esc to dismiss"
	default:
		status = "done — esc to dismiss"
	}
	head := "── " + o.title + " ── (" + strings.TrimSpace(status) + ")"
	return clip(head, o.w)
}
