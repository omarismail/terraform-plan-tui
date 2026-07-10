package assistant

import (
	"strings"
	"testing"
)

func TestCommandsDisplayOrder(t *testing.T) {
	want := []string{"doctor", "format", "test", "upgrade", "search", "coding"}
	// functional commands are executed by the workspace; their Placeholder is
	// usage text, not a not-yet-implemented notice.
	functional := map[string]bool{"coding": true}
	cmds := Commands()
	if len(cmds) != len(want) {
		t.Fatalf("Commands() returned %d commands, want %d", len(cmds), len(want))
	}
	for i, c := range cmds {
		if c.Name != want[i] {
			t.Errorf("Commands()[%d].Name = %q, want %q", i, c.Name, want[i])
		}
		if c.Summary == "" {
			t.Errorf("/%s has no Summary", c.Name)
		}
		// Every command's text must self-identify with its own name; true
		// placeholders must also say so, so users cannot mistake them for
		// executed commands.
		if !strings.HasPrefix(c.Placeholder, "/"+c.Name) {
			t.Errorf("/%s Placeholder does not start with its own name: %q", c.Name, c.Placeholder)
		}
		if !functional[c.Name] && !strings.Contains(c.Placeholder, "placeholder") {
			t.Errorf("/%s Placeholder does not say it is a placeholder", c.Name)
		}
	}
}

func TestLookup(t *testing.T) {
	c, ok := Lookup("upgrade")
	if !ok || c.Name != "upgrade" {
		t.Fatalf("Lookup(upgrade) = %+v, %v; want the upgrade command", c, ok)
	}
	if _, ok := Lookup("frobnicate"); ok {
		t.Fatalf("Lookup(frobnicate) found a command")
	}
	if _, ok := Lookup(""); ok {
		t.Fatalf("Lookup(\"\") found a command")
	}
}

func TestCommandsReturnsACopy(t *testing.T) {
	Commands()[0].Name = "mutated"
	if got := Commands()[0].Name; got != "doctor" {
		t.Fatalf("registry mutated through Commands(): first command is %q", got)
	}
}
