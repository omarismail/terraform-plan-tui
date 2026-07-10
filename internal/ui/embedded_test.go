package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/omarismail/terraform-plan-tui/internal/tfplan"
)

func loadEmbedded(t *testing.T, example string, w, h int) Model {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "examples", example, "plan.json"))
	if err != nil {
		t.Skipf("example %s not generated: %v", example, err)
	}
	g, err := tfplan.Parse(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	m := NewEmbedded(g)
	m.SetSize(w, h)
	return m
}

func assertDims(t *testing.T, m Model, w, h int) {
	t.Helper()
	lines := strings.Split(plain(m.View()), "\n")
	if len(lines) != h {
		t.Fatalf("View has %d lines, want %d", len(lines), h)
	}
	for i, l := range lines {
		if lw := len([]rune(l)); lw != w {
			t.Errorf("line %d width = %d, want %d", i, lw, w)
		}
	}
}

func TestEmbeddedRendersBodyOnly(t *testing.T) {
	m := loadEmbedded(t, "simple", 100, 20)
	assertDims(t, m, 100, 20)
	p := plain(m.View())
	for _, chrome := range []string{"tfplantui", "to add", "q quit"} {
		if strings.Contains(p, chrome) {
			t.Errorf("embedded view contains standalone chrome %q", chrome)
		}
	}
	if !strings.Contains(p, "random_id.seed") || !strings.Contains(p, "Layer 0") {
		t.Errorf("embedded view missing graph body\n%s", p)
	}
}

func TestEmbeddedIgnoresWindowSizeMsg(t *testing.T) {
	m := loadEmbedded(t, "simple", 100, 20)
	nm, cmd := m.Update(tea.WindowSizeMsg{Width: 31, Height: 7})
	m = nm.(Model)
	if cmd != nil {
		t.Errorf("WindowSizeMsg produced a command")
	}
	assertDims(t, m, 100, 20) // still the host-given size
}

func TestEmbeddedIgnoresQuitAndHelpKeys(t *testing.T) {
	m := loadEmbedded(t, "simple", 100, 20)
	before := m.View()

	for name, msg := range map[string]tea.KeyMsg{
		"q":      key("q"),
		"ctrl+c": {Type: tea.KeyCtrlC},
		"?":      key("?"),
	} {
		nm, cmd := m.Update(msg)
		m = nm.(Model)
		if cmd != nil {
			t.Errorf("%s produced a command in embedded mode", name)
		}
	}
	if m.showHelp {
		t.Errorf("? opened help in embedded mode")
	}
	if m.View() != before {
		t.Errorf("ignored keys changed the view")
	}
}

func TestEmbeddedNavigationAndExpandWork(t *testing.T) {
	m := loadEmbedded(t, "simple", 120, 24)
	m = send(m, "right")
	if m.grid.Col != 1 {
		t.Errorf("right: col = %d, want 1", m.grid.Col)
	}
	if got := m.selectedNode().Block; got != "random_pet.app" {
		t.Errorf("right: selection = %s, want random_pet.app", got)
	}
	m = send(m, "space")
	if !strings.Contains(plain(m.View()), "(known after apply)") {
		t.Errorf("space did not expand the selected card")
	}
	m = send(m, "t")
	if m.mode != modeList {
		t.Errorf("t did not switch to list mode")
	}
	assertDims(t, m, 120, 24)
}

func TestEmbeddedSearch(t *testing.T) {
	m := loadEmbedded(t, "simple", 100, 20)
	if m.Searching() {
		t.Fatalf("Searching before / pressed")
	}
	m = send(m, "/")
	if !m.Searching() {
		t.Fatalf("Searching = false after /")
	}
	// The search input takes over the last body line at unchanged total size.
	assertDims(t, m, 100, 20)
	lines := strings.Split(plain(m.View()), "\n")
	if !strings.HasPrefix(lines[len(lines)-1], "/") {
		t.Errorf("last line is not the search input: %q", lines[len(lines)-1])
	}

	m = send(m, "token", "enter")
	if m.Searching() {
		t.Errorf("Searching still true after enter")
	}
	if got := m.selectedNode().Block; got != "random_string.token" {
		t.Errorf("search jumped to %s, want random_string.token", got)
	}
	assertDims(t, m, 100, 20)
}

func TestEmbeddedSearchNoMatchThenEscape(t *testing.T) {
	m := loadEmbedded(t, "simple", 100, 20)
	m = send(m, "/", "zzz", "enter")
	lines := strings.Split(plain(m.View()), "\n")
	if !strings.Contains(lines[len(lines)-1], "no match for \"zzz\"") {
		t.Errorf("no-match message not on the last line: %q", lines[len(lines)-1])
	}
	assertDims(t, m, 100, 20)

	m = send(m, "esc") // dismiss the message, body reclaims the line
	if strings.Contains(plain(m.View()), "no match") {
		t.Errorf("esc did not clear the no-match message")
	}
	assertDims(t, m, 100, 20)
}

func TestEmbeddedContextLine(t *testing.T) {
	m := loadEmbedded(t, "simple", 100, 20)
	ctx := plain(m.ContextLine())
	if ctx == "" {
		t.Fatalf("ContextLine empty with a selection")
	}
	for _, want := range []string{"random_id.seed", "create"} {
		if !strings.Contains(ctx, want) {
			t.Errorf("ContextLine %q missing %q", ctx, want)
		}
	}
}

func TestEmbeddedResize(t *testing.T) {
	m := loadEmbedded(t, "medium", 140, 30)
	assertDims(t, m, 140, 30)
	m.SetSize(80, 12)
	assertDims(t, m, 80, 12)
}

func TestEmbeddedShortHeightRendersExactlyGranted(t *testing.T) {
	// The 3-row floor is standalone-only: an embedded View must never emit
	// more lines than SetSize granted, or it overflows the host's frame.
	m := loadEmbedded(t, "simple", 100, 2)
	assertDims(t, m, 100, 2)

	// The reserved search line fits inside the granted height too.
	m = send(m, "/")
	assertDims(t, m, 100, 2)
}

func TestStandaloneModelHasNoSearchLine(t *testing.T) {
	// The reserved last-line behavior is embedded-only: standalone keeps its
	// footer, so searchLineVisible must stay false there.
	m := loadUI(t, "simple", 120, 40)
	m = send(m, "/")
	if m.searchLineVisible() {
		t.Errorf("searchLineVisible = true in standalone mode")
	}
	if got := len(strings.Split(m.View(), "\n")); got != 40 {
		t.Errorf("standalone view height changed while searching: %d", got)
	}
}
