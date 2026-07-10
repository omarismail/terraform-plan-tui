package tfrun

// This file answers: how a Run's events reach a Bubble Tea program.

import tea "github.com/charmbracelet/bubbletea"

// EventMsg delivers one Run Event to the Bubble Tea program. The UI re-arms
// NextEvent after each EventMsg until Event.Done.
type EventMsg struct {
	Run   *Run
	Event Event
}

// NextEvent returns a tea.Cmd that receives the run's next Event. After the
// final Done event the channel closes and the cmd yields a nil msg (a no-op
// for Bubble Tea), so a stale re-arm never blocks or leaks a goroutine.
func (r *Run) NextEvent() tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-r.events
		if !ok {
			return nil
		}
		return EventMsg{Run: r, Event: ev}
	}
}
