package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/omarismail/terraform-plan-tui/internal/assistant"
	"github.com/omarismail/terraform-plan-tui/internal/tfconfig"
	"github.com/omarismail/terraform-plan-tui/internal/tfplan"
	"github.com/omarismail/terraform-plan-tui/internal/tfrun"
	"github.com/omarismail/terraform-plan-tui/internal/tfstate"
	"github.com/omarismail/terraform-plan-tui/internal/tfwatch"
)

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;?]*[a-zA-Z]")

func plain(s string) string { return ansiRe.ReplaceAllString(s, "") }

// absPath resolves a path relative to this package.
func absPath(t *testing.T, rel string) string {
	t.Helper()
	p, err := filepath.Abs(rel)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// stubTerraform installs a shell script as the terraform binary that answers
// validate/plan/apply with exit 0 and `show -json` by catting a fixture, so no
// real terraform is needed.
func stubTerraform(t *testing.T) {
	t.Helper()
	script := `#!/bin/sh
case "$1" in
  validate) echo "Success! The configuration is valid."; exit 0 ;;
  plan) echo "Plan: 2 to add, 0 to change, 0 to destroy."; exit 0 ;;
  apply) echo "Apply complete! Resources: 2 added, 0 changed, 0 destroyed."; exit 0 ;;
  show)
    if [ -n "$3" ]; then cat "$TFAITUI_PLAN_JSON"; else cat "$TFAITUI_STATE_JSON"; fi
    exit 0 ;;
  *) echo "unknown: $*" 1>&2; exit 1 ;;
esac
`
	path := filepath.Join(t.TempDir(), "terraform")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}
	t.Setenv("TFAITUI_TERRAFORM", path)
	t.Setenv("TFAITUI_PLAN_JSON", absPath(t, "../../examples/simple/plan.json"))
	t.Setenv("TFAITUI_STATE_JSON", absPath(t, "../tfstate/testdata/state.json"))
}

// newTestModel builds a root model sized to w×h, without a live file watcher.
func newTestModel(t *testing.T, dir string, w, h int) model {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	planFile := filepath.Join(t.TempDir(), "session.tfplan")
	m := newModel(ctx, cancel, dir, planFile)
	if m.watcher != nil {
		m.watcher.Close()
		m.watcher = nil
	}
	return update(m, tea.WindowSizeMsg{Width: w, Height: h})
}

func update(m model, msg tea.Msg) model {
	nm, _ := m.Update(msg)
	return nm.(model)
}

// installPlan installs a plan graph the way a real run's parse would: with the
// in-flight parse marked and the generation stamped, so onPlanParsed accepts it.
func installPlan(m model, g *tfplan.Graph) model {
	m.parsing = true
	m.parseID++
	return update(m, planParsedMsg{graph: g, id: m.parseID})
}

func updateC(m model, msg tea.Msg) (model, tea.Cmd) {
	nm, cmd := m.Update(msg)
	return nm.(model), cmd
}

func keyMsg(s string) tea.KeyMsg {
	switch s {
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "shift+tab":
		return tea.KeyMsg{Type: tea.KeyShiftTab}
	case "ctrl+c":
		return tea.KeyMsg{Type: tea.KeyCtrlC}
	case "backspace":
		return tea.KeyMsg{Type: tea.KeyBackspace}
	case "space", " ":
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}}
	default:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
	}
}

func sendKeys(m model, keys ...string) model {
	for _, k := range keys {
		m = update(m, keyMsg(k))
	}
	return m
}

// typeStr sends one KeyRunes message per rune (for typing into an input).
func typeStr(m model, s string) model {
	for _, r := range s {
		m = update(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	return m
}

func mustLoadConfig(t *testing.T, dir string) *tfconfig.Graph {
	t.Helper()
	g, err := tfconfig.Load(dir)
	if err != nil {
		t.Fatalf("load config %s: %v", dir, err)
	}
	return g
}

func mustParseState(t *testing.T, path string) *tfstate.State {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	st, err := tfstate.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func mustParsePlan(t *testing.T, path string) *tfplan.Graph {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	g, err := tfplan.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

const basicDir = "../tfconfig/testdata/basic"

// --- startup ----------------------------------------------------------------

func TestStartupRendersConfigCards(t *testing.T) {
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})
	p := plain(m.View())
	for _, want := range []string{"tfaitui", "1 Config", "Layer 0", "var.app_name"} {
		if !strings.Contains(p, want) {
			t.Errorf("startup view missing %q\n%s", want, p)
		}
	}
}

func TestEmptyDirStartupMessage(t *testing.T) {
	dir := t.TempDir()
	m := newTestModel(t, dir, 140, 36)
	_, err := tfconfig.Load(dir)
	if err == nil {
		t.Fatal("expected load error for empty dir")
	}
	m = update(m, configLoadedMsg{err: err})
	if !strings.Contains(plain(m.View()), "no .tf files") {
		t.Errorf("empty-dir view missing the scaffold hint\n%s", plain(m.View()))
	}
}

func TestTabSwitching(t *testing.T) {
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})
	m = update(m, stateLoadedMsg{state: mustParseState(t, absPath(t, "../tfstate/testdata/state.json"))})

	m = sendKeys(m, "2")
	if m.active != 1 {
		t.Fatalf("after '2', active = %d, want 1", m.active)
	}
	if !strings.Contains(plain(m.View()), "aws_vpc.main") {
		t.Errorf("State tab does not show state resources")
	}
	m = sendKeys(m, "1")
	if m.active != 0 {
		t.Fatalf("after '1', active = %d, want 0", m.active)
	}
	m = sendKeys(m, "tab")
	if m.active != 1 {
		t.Fatalf("after tab, active = %d, want 1", m.active)
	}
	// '3' is a no-op while no Plan tab exists.
	m = sendKeys(m, "3")
	if m.active != 1 {
		t.Errorf("'3' with no plan changed active to %d", m.active)
	}
}

// --- terraform runs ---------------------------------------------------------

func TestValidateOpensAndAutoClosesOutput(t *testing.T) {
	stubTerraform(t)
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})

	m, _ = updateC(m, keyMsg("v"))
	if m.run == nil {
		t.Fatal("validate run not started")
	}
	run := m.run
	if !strings.Contains(plain(m.View()), "terraform validate") {
		t.Errorf("output pane missing while running\n%s", plain(m.View()))
	}
	m, _ = updateC(m, tfrun.EventMsg{Run: run, Event: tfrun.Event{Line: "Success!"}})
	m, _ = updateC(m, tfrun.EventMsg{Run: run, Event: tfrun.Event{Done: true}})

	if m.run != nil {
		t.Error("run pointer not cleared after Done")
	}
	if m.showOutput {
		t.Error("output pane did not auto-close on validate success")
	}
	if !strings.Contains(m.flash, "validate passed") {
		t.Errorf("flash = %q, want validate passed", m.flash)
	}
}

func TestPlanFlowAddsTabAndSwitches(t *testing.T) {
	stubTerraform(t)
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})

	m, _ = updateC(m, keyMsg("p"))
	if m.run == nil {
		t.Fatal("plan run not started")
	}
	run := m.run
	if !strings.Contains(plain(m.View()), "terraform plan") {
		t.Errorf("output pane missing terraform plan title")
	}

	m, cmd := updateC(m, tfrun.EventMsg{Run: run, Event: tfrun.Event{Done: true}})
	if cmd == nil {
		t.Fatal("plan Done did not kick the parse command")
	}
	msg := cmd() // runs stub `show -json <planfile>`
	pp, ok := msg.(planParsedMsg)
	if !ok {
		t.Fatalf("expected planParsedMsg, got %T", msg)
	}
	m = update(m, pp)

	if m.plan == nil {
		t.Fatal("Plan pane not added after a plan with changes")
	}
	if m.active != 2 {
		t.Errorf("active = %d, want 2 (Plan tab)", m.active)
	}
	if !strings.Contains(plain(m.tabBarView()), "Plan") {
		t.Errorf("tab bar missing Plan\n%s", plain(m.tabBarView()))
	}
	if m.showOutput {
		t.Error("output pane did not auto-close after a successful plan")
	}
}

func TestPlanNoChangesAddsNoTab(t *testing.T) {
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})

	empty, err := tfplan.Parse([]byte(`{"format_version":"1.2","terraform_version":"1.9.0","resource_changes":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	m = installPlan(m, empty)

	if m.plan != nil {
		t.Error("Plan pane created for a no-change plan")
	}
	if m.active != 0 {
		t.Errorf("active changed to %d on a no-change plan", m.active)
	}
	if !strings.Contains(m.flash, "no changes") {
		t.Errorf("flash = %q, want no-changes message", m.flash)
	}
}

func TestApplyRemovesTabAndRefreshesState(t *testing.T) {
	stubTerraform(t)
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})
	m = installPlan(m, mustParsePlan(t, absPath(t, "../../examples/simple/plan.json")))
	if m.plan == nil {
		t.Fatal("precondition: plan pane should exist")
	}

	m, _ = updateC(m, keyMsg("a"))
	if m.run == nil || m.run.Kind != tfrun.KindApply {
		t.Fatal("apply run not started")
	}
	run := m.run
	m, cmd := updateC(m, tfrun.EventMsg{Run: run, Event: tfrun.Event{Done: true}})

	if m.plan != nil {
		t.Error("Plan pane not removed after successful apply")
	}
	if m.active != 1 {
		t.Errorf("active = %d, want 1 (State) after apply", m.active)
	}
	if cmd == nil {
		t.Fatal("apply success did not trigger a state refresh")
	}
	// Confirm the refresh lands.
	m = update(m, stateLoadedMsg{state: mustParseState(t, absPath(t, "../tfstate/testdata/state.json"))})
	if !strings.Contains(plain(m.View()), "aws_vpc.main") {
		t.Errorf("State pane not refreshed after apply")
	}
}

// --- watcher ----------------------------------------------------------------

func TestWatcherMarksPlanStale(t *testing.T) {
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})
	m = installPlan(m, mustParsePlan(t, absPath(t, "../../examples/simple/plan.json")))

	// Root-file change: plan goes stale and the config reloads.
	m = update(m, tfwatch.ChangedMsg{Event: tfwatch.Event{Paths: []string{"main.tf"}}})
	if !m.planStale || !m.plan.stale {
		t.Error("root change did not mark the plan stale")
	}
	if !strings.Contains(m.plan.Title(), "*") {
		t.Errorf("plan title = %q, want a stale marker", m.plan.Title())
	}
	if !strings.Contains(m.flash, "reloaded") {
		t.Errorf("flash = %q, want reloaded(...)", m.flash)
	}

	// Subdirectory-only change: stale, but a module-files-changed message.
	m2 := newTestModel(t, dir, 140, 36)
	m2 = update(m2, configLoadedMsg{graph: mustLoadConfig(t, dir)})
	m2 = installPlan(m2, mustParsePlan(t, absPath(t, "../../examples/simple/plan.json")))
	m2 = update(m2, tfwatch.ChangedMsg{Event: tfwatch.Event{Paths: []string{filepath.Join("modules", "dns", "main.tf")}}})
	if !m2.planStale {
		t.Error("subdir change did not mark the plan stale")
	}
	if !strings.Contains(m2.flash, "module files changed") {
		t.Errorf("flash = %q, want module-files-changed message", m2.flash)
	}
}

// --- chat -------------------------------------------------------------------

func TestChatSlashPlaceholderPane(t *testing.T) {
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})

	m = sendKeys(m, ":") // focus chat
	if !m.chat.focused {
		t.Fatal("':' did not focus the chat box")
	}
	m = typeStr(m, "/doctor")
	m = sendKeys(m, "enter")

	if !m.output.open || m.output.title != "/doctor" {
		t.Fatalf("output pane not opened for /doctor (open=%v title=%q)", m.output.open, m.output.title)
	}
	if !strings.Contains(plain(m.View()), "placeholder") {
		t.Errorf("placeholder text not shown\n%s", plain(m.View()))
	}
}

func TestUnknownCommandFlash(t *testing.T) {
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})

	m = sendKeys(m, ":")
	m = typeStr(m, "/nope")
	m = sendKeys(m, "enter")
	if !strings.Contains(m.flash, "unknown command /nope") {
		t.Errorf("flash = %q, want unknown-command message", m.flash)
	}
}

func TestPromptBlockedWhileRunActive(t *testing.T) {
	stubTerraform(t)
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})

	m, _ = updateC(m, keyMsg("v")) // start a run and leave it active
	if m.run == nil {
		t.Fatal("run not active")
	}
	m = sendKeys(m, ":")
	m = typeStr(m, "please scaffold a bucket")
	m = sendKeys(m, "enter")

	if m.turn != nil {
		t.Error("a claude turn started while a run was active")
	}
	if !strings.Contains(m.flash, "terraform is running") {
		t.Errorf("flash = %q, want busy message", m.flash)
	}
}

// --- capture regression (the critical correctness property) -----------------

func TestConfigSearchCapturesHotkeys(t *testing.T) {
	stubTerraform(t) // so a leaked 'v'/'p' would actually start a run
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})

	m = sendKeys(m, "/") // open config search
	if !m.config.searching {
		t.Fatal("'/' did not open config search")
	}
	m = typeStr(m, "vpa1q") // every rune is also a global hotkey

	if got := m.config.search.Value(); got != "vpa1q" {
		t.Errorf("search value = %q, want vpa1q", got)
	}
	if m.run != nil {
		t.Error("a terraform run started from captured keys")
	}
	if m.plan != nil {
		t.Error("a Plan tab appeared from captured keys")
	}
	if m.active != 0 {
		t.Errorf("tab switched to %d from captured keys", m.active)
	}
}

// TestChatSlashMenu drives the completion dropdown end to end: '/' opens it
// with every command, typing filters it, up/down wrap the selection, tab
// completes without submitting, and enter completes and submits.
func TestChatSlashMenu(t *testing.T) {
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})

	m = sendKeys(m, ":")
	m = typeStr(m, "/")
	if got, want := len(m.chat.menu), len(assistant.Commands()); got != want {
		t.Fatalf("menu entries = %d, want %d", got, want)
	}
	if !strings.Contains(plain(m.View()), "▸ /doctor") {
		t.Errorf("view does not show the selected menu row:\n%s", plain(m.View()))
	}

	// up from the first entry wraps to the last; down wraps back.
	last := assistant.Commands()[len(assistant.Commands())-1].Name
	m = sendKeys(m, "up")
	if got := m.chat.menu[m.chat.menuSel].Name; got != last {
		t.Errorf("after up: selected %q, want %q (wrap)", got, last)
	}
	m = sendKeys(m, "down")
	if got := m.chat.menu[m.chat.menuSel].Name; got != "doctor" {
		t.Errorf("after down: selected %q, want doctor", got)
	}

	// Typing filters; tab completes without submitting.
	m = typeStr(m, "f")
	if len(m.chat.menu) != 1 || m.chat.menu[0].Name != "format" {
		t.Fatalf("filter '/f': menu = %+v, want just format", m.chat.menu)
	}
	m = sendKeys(m, "tab")
	if got := m.chat.value(); got != "/format" {
		t.Errorf("tab completed to %q, want /format", got)
	}
	if m.chat.menuOpen() {
		t.Error("menu still open after tab completion")
	}
	if m.output.open {
		t.Error("tab must not submit")
	}
	if !m.chat.focused {
		t.Error("chat lost focus on tab completion")
	}

	// Enter on a menu selection completes and submits the command.
	m.chat.setValue("")
	m = typeStr(m, "/upg")
	m = sendKeys(m, "enter")
	if !m.output.open || !strings.Contains(plain(m.output.View("")), "/upgrade") {
		t.Errorf("enter did not submit /upgrade (output open=%v)", m.output.open)
	}
	if m.chat.focused || m.chat.value() != "" {
		t.Errorf("accepted submission must clear+blur (focused=%v value=%q)", m.chat.focused, m.chat.value())
	}
}

// TestChatSlashMenuEscLayers pins esc ordering: the first esc closes the menu
// but keeps focus, the second blurs the chat.
func TestChatSlashMenuEscLayers(t *testing.T) {
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})

	m = sendKeys(m, ":")
	m = typeStr(m, "/do")
	if !m.chat.menuOpen() {
		t.Fatal("menu did not open for /do")
	}
	m = sendKeys(m, "esc")
	if m.chat.menuOpen() {
		t.Error("first esc should close the menu")
	}
	if !m.chat.focused {
		t.Error("first esc must keep chat focus")
	}
	if got := m.chat.value(); got != "/do" {
		t.Errorf("input = %q, want /do preserved", got)
	}
	m = sendKeys(m, "esc")
	if m.chat.focused {
		t.Error("second esc should blur the chat")
	}

	// Arguments close the menu: '/search foo' is no longer a bare command.
	m = sendKeys(m, ":")
	m.chat.setValue("")
	m = typeStr(m, "/search x")
	if m.chat.menuOpen() {
		t.Error("menu must close once arguments begin")
	}
}

// TestCodingCommandSwitchesAgent covers /coding with an argument: direct
// switch, case-folded lookup, and the keep-text behavior on unknown names.
func TestCodingCommandSwitchesAgent(t *testing.T) {
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})

	if m.agent.Name != "claude" {
		t.Fatalf("default agent = %q, want claude", m.agent.Name)
	}

	m = sendKeys(m, ":")
	m = typeStr(m, "/coding codex")
	m = sendKeys(m, "enter")
	if m.agent.Name != "codex" {
		t.Errorf("agent = %q, want codex", m.agent.Name)
	}
	if !strings.Contains(m.flash, "coding agent: codex") {
		t.Errorf("flash = %q, want the switch confirmation", m.flash)
	}
	if m.chat.focused || m.chat.value() != "" {
		t.Error("accepted /coding must clear and blur the chat")
	}
	if !strings.Contains(m.chat.input.Placeholder, "codex") {
		t.Errorf("placeholder = %q, want it to name the selected agent", m.chat.input.Placeholder)
	}

	// Unknown agent: flash + input preserved for fixing in place.
	m = sendKeys(m, ":")
	m = typeStr(m, "/coding gemini")
	m = sendKeys(m, "enter")
	if m.agent.Name != "codex" {
		t.Errorf("agent changed to %q on unknown name", m.agent.Name)
	}
	if !strings.Contains(m.flash, "unknown agent gemini") {
		t.Errorf("flash = %q, want unknown-agent message", m.flash)
	}
	if got := m.chat.value(); got != "/coding gemini" {
		t.Errorf("chat value = %q, want the text preserved", got)
	}
}

// TestCodingPicker covers bare /coding: the modal picker opens on the current
// agent, up/down wrap, enter applies, esc cancels, and other keys (including
// the v/p/a hotkeys) are swallowed while it is open.
func TestCodingPicker(t *testing.T) {
	stubTerraform(t) // a leaked 'v' would start a real run
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})

	m = sendKeys(m, ":")
	m = typeStr(m, "/coding")
	m = sendKeys(m, "enter")
	if m.agentPicker != 0 {
		t.Fatalf("agentPicker = %d, want 0 (claude is current)", m.agentPicker)
	}
	if !strings.Contains(plain(m.View()), "▸ claude") {
		t.Error("picker overlay not rendered")
	}

	// Hotkeys must not leak while the picker is modal.
	m = sendKeys(m, "v", "p", "a", "1")
	if m.run != nil {
		t.Fatal("a terraform run started from picker keys")
	}

	m = sendKeys(m, "down", "down") // claude -> opencode -> codex
	m = sendKeys(m, "enter")
	if m.agentPicker != -1 {
		t.Error("picker still open after enter")
	}
	if m.agent.Name != "codex" {
		t.Errorf("agent = %q, want codex", m.agent.Name)
	}

	// esc cancels without changing the agent.
	m = sendKeys(m, ":")
	m = typeStr(m, "/coding")
	m = sendKeys(m, "enter", "down", "esc")
	if m.agentPicker != -1 {
		t.Error("picker still open after esc")
	}
	if m.agent.Name != "codex" {
		t.Errorf("esc changed the agent to %q", m.agent.Name)
	}
}

// TestPromptUsesSelectedAgent proves a submitted prompt shells out to the
// /coding selection with a live feed: a codex stub streams two lines that
// land in the output pane, whose title names the agent.
func TestPromptUsesSelectedAgent(t *testing.T) {
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})

	stub := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\necho scanning main.tf\necho done editing\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TFAITUI_CODEX", stub)

	m = sendKeys(m, ":")
	m = typeStr(m, "/coding codex")
	m = sendKeys(m, "enter", ":")
	m = typeStr(m, "add a variable")
	m = sendKeys(m, "enter")
	if m.turn == nil {
		t.Fatalf("no turn started (flash %q)", m.flash)
	}
	if m.turn.Agent.Name != "codex" {
		t.Errorf("turn agent = %q, want codex", m.turn.Agent.Name)
	}
	if title := plain(m.output.View("")); !strings.Contains(title, "codex") {
		t.Errorf("output pane title does not name the agent:\n%s", title)
	}

	// Pump the two streamed lines (not Done yet — success auto-closes the
	// pane) and check the live feed landed.
	for range 2 {
		m = update(m, m.turn.NextEvent()())
	}
	out := plain(m.output.View(""))
	if !strings.Contains(out, "scanning main.tf") || !strings.Contains(out, "done editing") {
		t.Errorf("output pane missing the streamed feed:\n%s", out)
	}

	m = drainTurnEvents(t, m)
	if m.output.open {
		t.Error("output pane still open after a successful turn")
	}
	if !strings.Contains(m.flash, "codex finished") {
		t.Errorf("flash = %q, want codex finished", m.flash)
	}
}

// drainTurnEvents pumps the active turn's events through the model until the
// turn completes. The test is the channel's only consumer (the Bubble Tea
// program is not running here), so arming NextEvent directly is safe.
func drainTurnEvents(t *testing.T, m model) model {
	t.Helper()
	for range 200 { // bounded: the stub emits a handful of events
		if m.turn == nil {
			return m
		}
		msg := m.turn.NextEvent()() // blocks until the next event
		if msg == nil {
			break // channel closed
		}
		m = update(m, msg)
	}
	if m.turn != nil {
		t.Fatal("turn did not complete")
	}
	return m
}

// TestFailedSearchHintsSlashCommand pins the did-you-mean affordance: typing
// /doctor with the pane focused opens search (the '/' is swallowed) and the
// query "doctor" finds no node — the failure message must redirect to the chat.
func TestFailedSearchHintsSlashCommand(t *testing.T) {
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})

	m = sendKeys(m, "/")
	m = typeStr(m, "doctor")
	m = sendKeys(m, "enter")
	if want := "press : then type /doctor"; !strings.Contains(m.config.searchMsg, want) {
		t.Errorf("searchMsg = %q, want it to contain %q", m.config.searchMsg, want)
	}

	// A query that is not a command keeps the plain message.
	m = sendKeys(m, "/")
	m = typeStr(m, "no_such_node")
	m = sendKeys(m, "enter")
	if strings.Contains(m.config.searchMsg, "press :") {
		t.Errorf("searchMsg = %q, plain no-match message expected", m.config.searchMsg)
	}
}

// --- edit overlay -----------------------------------------------------------

func copyDir(t *testing.T, src string) string {
	t.Helper()
	dst := t.TempDir()
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, e.Name()), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dst
}

func TestEditOverlaySaves(t *testing.T) {
	dir := copyDir(t, absPath(t, "../tfconfig/testdata/edit"))
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})

	if !m.config.selectAddr("var.app_name") {
		t.Fatal("could not select var.app_name")
	}
	m = sendKeys(m, "e")
	if !m.config.editor.open {
		t.Fatal("'e' did not open the edit overlay")
	}
	if !m.config.CapturingInput() {
		t.Fatal("edit overlay is not capturing input")
	}
	// Move to the appended `default` row and edit it.
	m = sendKeys(m, "down", "enter")
	m = typeStr(m, `"prod"`)
	m, cmd := updateC(m, keyMsg("enter"))
	if cmd == nil {
		t.Fatal("save produced no command")
	}
	msg := cmd()
	edited, ok := msg.(configEditedMsg)
	if !ok {
		t.Fatalf("expected configEditedMsg, got %T", msg)
	}
	if edited.addr != "var.app_name" || edited.attr != "default" {
		t.Fatalf("edited = %+v", edited)
	}
	m = update(m, msg)

	if m.config.editor.open {
		t.Error("overlay still open after a successful save")
	}
	if !strings.Contains(m.flash, "saved var.app_name.default") {
		t.Errorf("flash = %q", m.flash)
	}
	data, err := os.ReadFile(filepath.Join(dir, "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	if !strings.Contains(src, "default") || !strings.Contains(src, `"prod"`) {
		t.Errorf("file not updated:\n%s", src)
	}
	if !strings.Contains(src, "# leading comment stays") {
		t.Errorf("comment not preserved:\n%s", src)
	}
}

// --- quit confirmation ------------------------------------------------------

func TestQuitConfirmDuringApply(t *testing.T) {
	stubTerraform(t)
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})
	m = installPlan(m, mustParsePlan(t, absPath(t, "../../examples/simple/plan.json")))

	m, _ = updateC(m, keyMsg("a"))
	if m.run == nil {
		t.Fatal("apply run not started")
	}
	run := m.run

	// First q: arm and warn, do not quit.
	m, cmd := updateC(m, keyMsg("q"))
	if !m.quitArmed {
		t.Fatal("first q did not arm the quit confirmation")
	}
	if m.quitting {
		t.Fatal("first q set quitting")
	}
	if !strings.Contains(m.flash, "apply running") {
		t.Errorf("flash = %q, want apply-running warning", m.flash)
	}
	_ = cmd

	// Second q: interrupt and wait for Done.
	m, _ = updateC(m, keyMsg("q"))
	if !m.quitting {
		t.Fatal("second q did not set quitting")
	}

	// The Done event then quits.
	_, quitCmd := updateC(m, tfrun.EventMsg{Run: run, Event: tfrun.Event{Done: true, Err: nil}})
	if quitCmd == nil {
		t.Fatal("Done during quitting did not return a quit command")
	}
	if _, ok := quitCmd().(tea.QuitMsg); !ok {
		t.Errorf("expected tea.QuitMsg, got %T", quitCmd())
	}
}

func TestQuitArmDoesNotSurviveRunEnd(t *testing.T) {
	stubTerraform(t)
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})
	m = installPlan(m, mustParsePlan(t, absPath(t, "../../examples/simple/plan.json")))

	m, _ = updateC(m, keyMsg("a"))
	if m.run == nil {
		t.Fatal("apply run not started")
	}
	run := m.run
	m, _ = updateC(m, keyMsg("q")) // arm during the apply
	if !m.quitArmed {
		t.Fatal("first q did not arm the quit confirmation")
	}
	armedID := m.quitID

	m, _ = updateC(m, tfrun.EventMsg{Run: run, Event: tfrun.Event{Done: true}})
	if m.quitArmed {
		t.Error("quitArmed survived the run it was armed for")
	}
	if m.quitID == armedID {
		t.Error("quitID not bumped on run end — the pending disarm tick could still act")
	}

	// A new plan run inside the old 3s window: a single q must warn, not quit.
	m, _ = updateC(m, keyMsg("p"))
	if m.run == nil {
		t.Fatal("plan run not started")
	}
	m, _ = updateC(m, keyMsg("q"))
	if m.quitting {
		t.Error("single q interrupted a new run without confirmation")
	}
	if !m.quitArmed {
		t.Error("q during the new run did not arm the confirmation")
	}
}

func TestNewRunClearsLeftoverQuitArm(t *testing.T) {
	stubTerraform(t)
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})

	m.quitArmed = true // leftover arm from a previous run
	m.quitID = 7
	m, _ = updateC(m, keyMsg("p"))
	if m.run == nil {
		t.Fatal("plan run not started")
	}
	if m.quitArmed {
		t.Error("startRun kept a leftover quitArmed")
	}
	if m.quitID == 7 {
		t.Error("startRun did not bump quitID — the leftover disarm tick could still act")
	}
	m, _ = updateC(m, keyMsg("q"))
	if m.quitting {
		t.Error("single q quit a fresh run via a leftover arm")
	}
}

// --- plan parse window --------------------------------------------------------

func TestParseWindowCountsAsBusy(t *testing.T) {
	stubTerraform(t)
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})

	m, _ = updateC(m, keyMsg("p"))
	if m.run == nil {
		t.Fatal("plan run not started")
	}
	run := m.run
	m, cmd := updateC(m, tfrun.EventMsg{Run: run, Event: tfrun.Event{Done: true}})
	if cmd == nil {
		t.Fatal("plan Done did not kick the parse command")
	}
	if !m.parsing {
		t.Fatal("parse window not marked in flight")
	}

	// v/p/a and chat prompts are all rejected until the parse lands.
	m, _ = updateC(m, keyMsg("v"))
	if m.run != nil {
		t.Error("validate started during the plan-parse window")
	}
	if !strings.Contains(m.flash, "already in progress") {
		t.Errorf("flash = %q, want run-in-progress message", m.flash)
	}
	m = sendKeys(m, ":")
	m = typeStr(m, "scaffold a bucket")
	m = sendKeys(m, "enter")
	if m.turn != nil {
		t.Error("a claude turn started during the plan-parse window")
	}
	if !strings.Contains(m.flash, "terraform is running") {
		t.Errorf("flash = %q, want busy message", m.flash)
	}

	// The parse landing releases the busy state and installs the plan.
	m = update(m, cmd())
	if m.parsing {
		t.Error("parsing still set after the parse landed")
	}
	if m.plan == nil {
		t.Error("plan pane not installed after the parse landed")
	}
}

func TestStalePlanParseDropped(t *testing.T) {
	stubTerraform(t)
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})

	// A validate run is streaming; a planParsedMsg from an old, superseded
	// parse must not install a plan or close/hijack the running output pane.
	m, _ = updateC(m, keyMsg("v"))
	if m.run == nil {
		t.Fatal("validate run not started")
	}
	m = update(m, planParsedMsg{graph: mustParsePlan(t, absPath(t, "../../examples/simple/plan.json")), id: 1})

	if m.plan != nil {
		t.Error("stale planParsedMsg installed a plan pane")
	}
	if !m.output.open || m.output.status != outRunning {
		t.Errorf("stale planParsedMsg hijacked the running output pane (open=%v status=%d)", m.output.open, m.output.status)
	}
	if m.active == 2 {
		t.Error("stale planParsedMsg switched tabs")
	}
}

func TestPlanBornStale(t *testing.T) {
	stubTerraform(t)
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})

	// Files change while the plan run is executing: the plan lands stale.
	m, _ = updateC(m, keyMsg("p"))
	run := m.run
	m = update(m, tfwatch.ChangedMsg{Event: tfwatch.Event{Paths: []string{"main.tf"}}})
	m, cmd := updateC(m, tfrun.EventMsg{Run: run, Event: tfrun.Event{Done: true}})
	if cmd == nil {
		t.Fatal("plan Done did not kick the parse command")
	}
	m = update(m, cmd())
	if m.plan == nil {
		t.Fatal("plan pane not installed")
	}
	if !m.planStale || !m.plan.stale {
		t.Error("plan that raced a file change was installed fresh")
	}

	// A fresh re-plan resets the dirty tracking: this one lands fresh.
	m, _ = updateC(m, keyMsg("p"))
	run = m.run
	m, cmd = updateC(m, tfrun.EventMsg{Run: run, Event: tfrun.Event{Done: true}})
	m = update(m, cmd())
	if m.planStale {
		t.Error("clean re-plan still marked stale")
	}
}

func TestChangeDuringParseWindowMarksPlanStale(t *testing.T) {
	stubTerraform(t)
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})

	// The change arrives between the run's Done and the parse landing.
	m, _ = updateC(m, keyMsg("p"))
	run := m.run
	m, cmd := updateC(m, tfrun.EventMsg{Run: run, Event: tfrun.Event{Done: true}})
	if cmd == nil {
		t.Fatal("plan Done did not kick the parse command")
	}
	m = update(m, tfwatch.ChangedMsg{Event: tfwatch.Event{Paths: []string{"main.tf"}}})
	m = update(m, cmd())

	if m.plan == nil {
		t.Fatal("plan pane not installed")
	}
	if !m.planStale || !m.plan.stale {
		t.Error("plan that raced a file change during the parse window was installed fresh")
	}
}

func TestNoChangesRePlanRetiresPlanPane(t *testing.T) {
	stubTerraform(t)
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})
	m = installPlan(m, mustParsePlan(t, absPath(t, "../../examples/simple/plan.json")))
	if m.plan == nil || m.active != 2 {
		t.Fatal("precondition: plan pane installed and active")
	}

	// A re-plan overwrote the plan file with a no-op plan: the old pane must
	// retire — its diff no longer matches what 'a' would apply.
	empty, err := tfplan.Parse([]byte(`{"format_version":"1.2","terraform_version":"1.9.0","resource_changes":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	m = installPlan(m, empty)
	if m.plan != nil {
		t.Error("previous Plan pane kept after a no-changes re-plan")
	}
	if m.active >= m.tabCount() {
		t.Errorf("active = %d with only %d tabs", m.active, m.tabCount())
	}
	m, _ = updateC(m, keyMsg("a"))
	if m.run != nil {
		t.Error("'a' started an apply with no plan pane")
	}
}

func TestPlanParseErrorMarksExistingPlanStale(t *testing.T) {
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})
	m = installPlan(m, mustParsePlan(t, absPath(t, "../../examples/simple/plan.json")))

	// A re-plan overwrote the plan file, but its parse failed: the displayed
	// graph no longer matches the file, so apply must be blocked.
	m.parsing = true
	m.parseID++
	m = update(m, planParsedMsg{err: errors.New("boom"), id: m.parseID})
	if m.plan == nil {
		t.Fatal("plan pane dropped on a parse error")
	}
	if !m.planStale || !m.plan.stale {
		t.Error("parse error left the displayed plan applyable")
	}
	m, _ = updateC(m, keyMsg("a"))
	if m.run != nil {
		t.Error("'a' applied a plan file that does not match the displayed graph")
	}
}

// --- chat input preservation --------------------------------------------------

func TestChatKeepsTextWhileBusy(t *testing.T) {
	stubTerraform(t)
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})

	m, _ = updateC(m, keyMsg("v")) // start a run and leave it active
	m = sendKeys(m, ":")
	m = typeStr(m, "scaffold a bucket")
	m = sendKeys(m, "enter")

	if got := m.chat.value(); got != "scaffold a bucket" {
		t.Errorf("busy-blocked prompt destroyed: chat = %q", got)
	}
	if !m.chat.focused {
		t.Error("busy-blocked submit dropped chat focus")
	}
}

func TestChatKeepsTextOnUnknownCommand(t *testing.T) {
	dir := absPath(t, basicDir)
	m := newTestModel(t, dir, 140, 36)
	m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})

	m = sendKeys(m, ":")
	m = typeStr(m, "/nope")
	m = sendKeys(m, "enter")
	if !strings.Contains(m.flash, "unknown command /nope") {
		t.Fatalf("flash = %q, want unknown-command message", m.flash)
	}
	if got := m.chat.value(); got != "/nope" {
		t.Errorf("mistyped command destroyed: chat = %q", got)
	}
	if !m.chat.focused {
		t.Error("unknown command dropped chat focus")
	}

	// Fixing it in place then submits, and only then clears and blurs.
	m = sendKeys(m, "backspace", "backspace", "backspace", "backspace")
	m = typeStr(m, "doctor")
	m = sendKeys(m, "enter")
	if !m.output.open || m.output.title != "/doctor" {
		t.Fatalf("fixed command not accepted (open=%v title=%q)", m.output.open, m.output.title)
	}
	if got := m.chat.value(); got != "" {
		t.Errorf("accepted submission left chat = %q, want empty", got)
	}
	if m.chat.focused {
		t.Error("accepted submission left the chat focused")
	}
}

// --- editor windowing ---------------------------------------------------------

func TestEditorWindowsSelectionIntoView(t *testing.T) {
	e := newEditor(newStyles())
	n := &tfconfig.Node{Addr: "aws_instance.big", Kind: tfconfig.KindResource}
	for i := 0; i < 30; i++ {
		n.Attrs = append(n.Attrs, tfconfig.Attr{Name: fmt.Sprintf("attr%02d", i), Expr: fmt.Sprintf("%d", i)})
	}
	e.openFor(n)
	e.SetSize(60, 12)

	for i := 0; i < 25; i++ {
		e.update(keyMsg("down"), nil)
	}
	if e.sel != 25 {
		t.Fatalf("sel = %d, want 25", e.sel)
	}
	view := plain(e.View())
	if lines := strings.Split(view, "\n"); len(lines) != 12 {
		t.Fatalf("view has %d lines, want exactly 12", len(lines))
	}
	if !strings.Contains(view, "▸ attr25") {
		t.Errorf("selected row not visible in the windowed view:\n%s", view)
	}
	if strings.Contains(view, "attr00") {
		t.Errorf("windowed view still shows the first row:\n%s", view)
	}

	// The active edit input stays visible too, even on the last row.
	for i := 0; i < 4; i++ {
		e.update(keyMsg("down"), nil)
	}
	e.update(keyMsg("enter"), nil)
	if !e.editing {
		t.Fatal("enter did not start editing")
	}
	view = plain(e.View())
	if !strings.Contains(view, "▸ attr29") {
		t.Errorf("edit input on the last row fell out of view:\n%s", view)
	}
}

// --- output tail cap ----------------------------------------------------------

func TestOutputPaneCapsRetainedLines(t *testing.T) {
	o := &outputPane{styles: newStyles()}
	o.start("terraform apply", outRunning)
	total := 5 * outputKeep
	for i := 0; i < total; i++ {
		o.append(fmt.Sprintf("line-%d", i))
	}
	if len(o.lines) >= 2*outputKeep {
		t.Errorf("retained %d lines, want < %d", len(o.lines), 2*outputKeep)
	}
	if got := o.lines[len(o.lines)-1]; got != fmt.Sprintf("line-%d", total-1) {
		t.Errorf("last retained line = %q, want line-%d", got, total-1)
	}
	o.SetSize(40, 4)
	if view := plain(o.View("")); !strings.Contains(view, fmt.Sprintf("line-%d", total-1)) {
		t.Errorf("view lost the newest line:\n%s", view)
	}
}
