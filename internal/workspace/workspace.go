// Package workspace is the multi-pane agent TUI for a Terraform directory:
// Config, State, and (conditional) Plan panes, a docked output log, and a chat
// box that drives terraform runs and a headless claude, live-reloading the
// config as .tf files change.
package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/omarismail/terraform-plan-tui/internal/assistant"
	"github.com/omarismail/terraform-plan-tui/internal/tfconfig"
	"github.com/omarismail/terraform-plan-tui/internal/tfplan"
	"github.com/omarismail/terraform-plan-tui/internal/tfrun"
	"github.com/omarismail/terraform-plan-tui/internal/tfstate"
	"github.com/omarismail/terraform-plan-tui/internal/tfwatch"
)

// config holds Run options.
type config struct {
	altScreen bool
	progOpts  []tea.ProgramOption
}

// Option configures Run.
type Option func(*config)

// WithAltScreen runs the program in the alternate screen buffer.
func WithAltScreen(v bool) Option { return func(c *config) { c.altScreen = v } }

// WithProgramOptions passes extra Bubble Tea program options through (used by
// tests to attach fake input/output).
func WithProgramOptions(opts ...tea.ProgramOption) Option {
	return func(c *config) { c.progOpts = append(c.progOpts, opts...) }
}

// Run opens the agent TUI on a Terraform directory, blocking until quit.
func Run(ctx context.Context, dir string, opts ...Option) error {
	cfg := config{}
	for _, o := range opts {
		o(&cfg)
	}

	// One plan file per session: two sessions must never share it.
	f, err := os.CreateTemp("", "tfaitui-*.tfplan")
	if err != nil {
		return fmt.Errorf("create plan file: %w", err)
	}
	planFile := f.Name()
	f.Close()
	defer os.Remove(planFile)

	// runCtx cancels in-flight subprocesses on quit without ending the program
	// itself — the program is stopped explicitly (below) so it can wait for the
	// terminal Done event of a canceled run.
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	m := newModel(runCtx, cancel, dir, planFile)
	if m.watcher != nil {
		defer m.watcher.Close()
	}

	var progOpts []tea.ProgramOption
	if cfg.altScreen {
		progOpts = append(progOpts, tea.WithAltScreen())
	}
	progOpts = append(progOpts, cfg.progOpts...)

	p := tea.NewProgram(m, progOpts...)
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			p.Quit()
		case <-done:
		}
	}()

	_, err = p.Run()
	return err
}

// model is the root Bubble Tea model. Panes are pointer types so their state
// survives the root's value copies.
type model struct {
	ctx      context.Context
	cancel   context.CancelFunc
	dir      string
	planFile string

	width, height int
	ready         bool

	// results of the last relayout.
	bodyH, outputH int
	showOutput     bool

	config *configPane
	state  *statePane
	plan   *planPane // nil until a plan with changes exists
	output *outputPane
	active int // current tab index

	chat chatModel

	// agent is the coding CLI prompts shell out to; /coding changes it.
	agent assistant.CodingAgent
	// agentPicker is the /coding selection overlay (modal while >= 0 is its
	// selected row; -1 = closed).
	agentPicker int

	// At most one of run/turn is active (mutual exclusion).
	run     *tfrun.Run
	turn    *assistant.Turn
	watcher *tfwatch.Watcher

	planStale bool
	// parsing marks the async window between a plan run's Done event and its
	// planParsedMsg; it counts as busy so no second producer can start and be
	// hijacked by the late result. parseID stamps each parse so a result from
	// a superseded parse is dropped.
	parsing bool
	parseID int
	// planDirty records a file change seen between a plan run's start and its
	// plan landing, so a plan that raced the change is installed already stale.
	planDirty bool
	tfVersion string

	flash    string
	flashErr bool
	flashID  int

	quitArmed bool
	quitID    int
	quitting  bool

	spinner  spinner.Model
	showHelp bool

	styles styles
}

// newModel builds the root model and its panes. The file watcher is best
// effort: a failure to start it is non-fatal (the app runs without live reload).
func newModel(ctx context.Context, cancel context.CancelFunc, dir, planFile string) model {
	s := newStyles()
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(colHeader)

	m := model{
		ctx:         ctx,
		cancel:      cancel,
		dir:         dir,
		planFile:    planFile,
		config:      newConfigPane(dir, s),
		state:       newStatePane(s),
		output:      &outputPane{styles: s},
		chat:        newChat(),
		agent:       assistant.DefaultAgent(),
		agentPicker: -1,
		spinner:     sp,
		styles:      s,
	}
	if w, err := tfwatch.New(dir, tfwatch.DefaultDebounce); err == nil {
		m.watcher = w
	}
	return m
}

// Init kicks off the async startup loads and arms the watcher.
func (m model) Init() tea.Cmd {
	cmds := []tea.Cmd{reloadConfigCmd(m.dir), loadStateCmd(m.ctx, m.dir)}
	if m.watcher != nil {
		cmds = append(cmds, m.watcher.NextEvent())
	}
	return tea.Batch(cmds...)
}

// Update is the root message router (order matters; see the numbered steps).
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	// 1. resize
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.ready = true
		m.relayout()
		return m, nil

	// 2. async results (handled by the root; staleness enforced per producer)
	case configLoadedMsg:
		return m.onConfigLoaded(msg)
	case stateLoadedMsg:
		return m.onStateLoaded(msg)
	case planParsedMsg:
		return m.onPlanParsed(msg)
	case tfrun.EventMsg:
		return m.onRunEvent(msg)
	case assistant.TurnMsg:
		return m.onTurnEvent(msg)
	case tfwatch.ChangedMsg:
		return m.onWatchEvent(msg)
	case configEditedMsg:
		return m.onConfigEdited(msg)
	case flashClearMsg:
		if msg.id == m.flashID {
			m.flash, m.flashErr = "", false
		}
		return m, nil
	case quitDisarmMsg:
		if msg.id == m.quitID {
			m.quitArmed = false
		}
		return m, nil
	case spinner.TickMsg:
		return m.onSpinnerTick(msg)

	// 3. keys
	case tea.KeyMsg:
		return m.handleKey(msg)
	}

	// 4. everything else: chat if focused, else the active pane
	if m.chat.focused {
		var cmd tea.Cmd
		m.chat, cmd = m.chat.update(msg)
		return m, cmd
	}
	return m.forwardToActive(msg)
}

// handleKey implements the ordered key routing.
func (m model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	// a. ctrl+c always quits (subject to the apply/plan confirm).
	if key == "ctrl+c" {
		return m.tryQuit()
	}
	// Help swallows keys; esc/?/q close it.
	if m.showHelp {
		switch key {
		case "esc", "?", "q":
			m.showHelp = false
		}
		return m, nil
	}
	// The /coding agent picker is modal: up/down select, enter applies,
	// esc cancels, everything else is swallowed.
	if m.agentPicker >= 0 {
		return m.updateAgentPicker(key)
	}
	// b. chat focused -> the chat input.
	if m.chat.focused {
		return m.updateChat(msg)
	}
	// c. a pane capturing raw input -> forward, SKIP every global binding.
	// This is what stops typing an address from firing v/p/a/q.
	if m.activePane().CapturingInput() {
		return m.forwardToActive(msg)
	}
	// d. global keys.
	switch key {
	case "q":
		return m.tryQuit()
	case "?":
		m.showHelp = true
		return m, nil
	case ":", "i":
		return m, m.chat.focus()
	case "v":
		return m.startRun(tfrun.KindValidate)
	case "p":
		return m.startRun(tfrun.KindPlan)
	case "a":
		return m.startApply()
	case "1":
		return m.selectTab(0)
	case "2":
		return m.selectTab(1)
	case "3":
		return m.selectTab(2)
	case "tab":
		return m.cycleTab(1)
	case "shift+tab":
		return m.cycleTab(-1)
	case "esc":
		return m.handleEsc()
	}
	// e. everything else -> active pane.
	return m.forwardToActive(msg)
}

// forwardToActive routes a message to the active pane (which mutates in place).
func (m model) forwardToActive(msg tea.Msg) (tea.Model, tea.Cmd) {
	_, cmd := m.activePane().Update(msg)
	return m, cmd
}

// updateChat handles keys while the chat box is focused. With the completion
// menu open, up/down move its selection, tab completes without submitting,
// enter completes and submits, and esc closes the menu (esc again blurs).
func (m model) updateChat(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.chat.menuOpen() {
		switch msg.String() {
		case "up":
			m.chat.moveMenu(-1)
			return m, nil
		case "down":
			m.chat.moveMenu(1)
			return m, nil
		case "tab":
			m.chat.acceptMenu()
			return m, nil
		case "esc":
			m.chat.closeMenu()
			return m, nil
		case "enter":
			m.chat.acceptMenu()
			return m.submitChat(m.chat.value())
		}
	}
	switch msg.String() {
	case "esc":
		m.chat.blur()
		return m, nil
	case "enter":
		return m.submitChat(m.chat.value())
	}
	var cmd tea.Cmd
	m.chat, cmd = m.chat.update(msg)
	return m, cmd
}

// submitChat routes one chat submission through the assistant. Only an accepted
// submission clears and blurs the input; a busy-blocked or unknown-command one
// keeps the text and focus so the user can fix or resubmit it.
func (m model) submitChat(input string) (tea.Model, tea.Cmd) {
	req := assistant.Process(m.dir, input)
	switch req.Kind {
	case assistant.RequestEmpty:
		m.chat.setValue("")
		m.chat.blur()
		return m, nil
	case assistant.RequestUnknown:
		return m.withFlash("unknown command "+req.Unknown+" — try "+commandHint(), true, nil)
	case assistant.RequestSlash:
		// /coding is functional (agent selection touches no subprocess, so it
		// works even while a run streams); the rest show their placeholders.
		if req.Command.Name == "coding" {
			return m.handleCoding(req.Args)
		}
		if m.busy() {
			return m.withFlash(m.busyMessage(), true, nil)
		}
		m.chat.setValue("")
		m.chat.blur()
		m.output.show("/"+req.Command.Name, strings.Split(req.Command.Placeholder, "\n"))
		m.relayout()
		return m, nil
	case assistant.RequestPrompt:
		if m.busy() {
			return m.withFlash(m.busyMessage(), true, nil)
		}
		return m.startTurn(req.Prompt)
	}
	return m, nil
}

// --- terraform runs ---------------------------------------------------------

// startRun launches validate/plan/apply, enforcing single-producer exclusion.
func (m model) startRun(kind tfrun.Kind) (tea.Model, tea.Cmd) {
	if m.busy() {
		return m.withFlash("a run is already in progress", true, nil)
	}
	run, err := tfrun.Start(m.ctx, m.dir, kind, m.planFile)
	if err != nil {
		return m.withFlash(fmt.Sprintf("failed to start terraform %s: %s", kind, errShort(err)), true, nil)
	}
	m.run = run
	// A confirmation armed for a previous run must not carry over to this one
	// (bumping quitID also voids that run's pending disarm tick).
	m.quitArmed = false
	m.quitID++
	if kind == tfrun.KindPlan {
		m.planDirty = false // dirtiness is measured from this run's start
	}
	m.output.start("terraform "+string(kind), outRunning)
	m.relayout()
	return m, tea.Batch(run.NextEvent(), m.spinner.Tick)
}

// startApply runs apply only when a fresh plan file exists.
func (m model) startApply() (tea.Model, tea.Cmd) {
	if m.plan == nil || m.planStale {
		return m.withFlash("no plan — press p first", true, nil)
	}
	return m.startRun(tfrun.KindApply)
}

// startTurn launches a headless claude turn, clearing the chat input only once
// the turn actually starts (a failed start keeps the prompt for a retry).
func (m model) startTurn(prompt string) (tea.Model, tea.Cmd) {
	turn, err := assistant.StartTurn(m.ctx, m.dir, m.agent, prompt)
	if err != nil {
		return m.withFlash(m.agent.Name+" unavailable: "+errShort(err), true, nil)
	}
	m.chat.setValue("")
	m.chat.blur()
	m.turn = turn
	m.output.start(m.agent.Name, outRunning)
	m.relayout()
	return m, tea.Batch(turn.NextEvent(), m.spinner.Tick)
}

// commandHint lists every registered /command for the unknown-command flash.
func commandHint() string {
	names := make([]string, 0, len(assistant.Commands()))
	for _, c := range assistant.Commands() {
		names = append(names, "/"+c.Name)
	}
	return strings.Join(names, " ")
}

// handleCoding executes the /coding command: bare it opens the agent picker,
// with an argument it switches directly. An unknown name keeps the input so
// the user can fix it in place.
func (m model) handleCoding(args string) (tea.Model, tea.Cmd) {
	args = strings.TrimSpace(args)
	if args == "" {
		m.chat.setValue("")
		m.chat.blur()
		m.agentPicker = 0
		for i, a := range assistant.CodingAgents() {
			if a.Name == m.agent.Name {
				m.agentPicker = i
			}
		}
		return m, nil
	}
	agent, ok := assistant.LookupAgent(args)
	if !ok {
		return m.withFlash("unknown agent "+args+" — claude, opencode, or codex", true, nil)
	}
	m.agent = agent
	m.chat.setValue("")
	m.chat.blur()
	m.chat.setAgentHint(agent.Name)
	return m.withFlash("coding agent: "+agent.Name, false, nil)
}

// updateAgentPicker handles keys while the /coding picker overlay is open.
func (m model) updateAgentPicker(key string) (tea.Model, tea.Cmd) {
	agents := assistant.CodingAgents()
	switch key {
	case "up", "k":
		m.agentPicker = (m.agentPicker + len(agents) - 1) % len(agents)
	case "down", "j":
		m.agentPicker = (m.agentPicker + 1) % len(agents)
	case "enter":
		m.agent = agents[m.agentPicker]
		m.agentPicker = -1
		m.chat.setAgentHint(m.agent.Name)
		return m.withFlash("coding agent: "+m.agent.Name, false, nil)
	case "esc", "q":
		m.agentPicker = -1
	}
	return m, nil
}

// onRunEvent consumes one terraform run event (dropping stale ones).
func (m model) onRunEvent(msg tfrun.EventMsg) (tea.Model, tea.Cmd) {
	if msg.Run != m.run {
		return m, nil
	}
	if !msg.Event.Done {
		m.output.append(msg.Event.Line)
		return m, m.run.NextEvent()
	}
	kind := m.run.Kind
	m.run = nil
	// The run the quit confirmation was armed for is over; disarm it now so a
	// leftover q cannot interrupt whatever runs next within the tick window.
	m.quitArmed = false
	m.quitID++
	if m.quitting {
		return m, tea.Quit
	}
	return m.finishRun(kind, msg.Event.Err)
}

// finishRun applies the per-kind completion policy.
func (m model) finishRun(kind tfrun.Kind, runErr error) (tea.Model, tea.Cmd) {
	switch kind {
	case tfrun.KindValidate:
		if runErr != nil {
			m.output.status = outFailed
			return m.withFlash("validate failed — see output", true, nil)
		}
		m.output.open = false
		m.relayout()
		return m.withFlash("validate passed", false, nil)
	case tfrun.KindPlan:
		if runErr != nil {
			m.output.status = outFailed
			return m.withFlash("plan failed — see output", true, nil)
		}
		m.output.status = outDone
		m.parsing = true
		m.parseID++
		return m, parsePlanCmd(m.ctx, m.dir, m.planFile, m.parseID)
	case tfrun.KindApply:
		return m.finishApply(runErr)
	}
	return m, nil
}

// finishApply handles apply completion (success removes the Plan pane and
// refreshes state; failure keeps them and marks the plan stale).
func (m model) finishApply(runErr error) (tea.Model, tea.Cmd) {
	if runErr != nil {
		m.output.status = outFailed
		m.markPlanStale()
		return m.withFlash("apply failed — state may have changed, press p to re-plan", true, nil)
	}
	m.plan = nil
	m.planStale = false
	os.Remove(m.planFile)
	m.active = 1 // State tab
	m.output.open = false
	m.relayout()
	return m.withFlash("apply complete — state refreshed", false, loadStateCmd(m.ctx, m.dir))
}

// onPlanParsed installs the Plan pane, or reports "no changes". A result from
// a superseded parse is dropped so a late arrival can never close or hijack a
// newer producer's output pane.
func (m model) onPlanParsed(msg planParsedMsg) (tea.Model, tea.Cmd) {
	if !m.parsing || msg.id != m.parseID {
		return m, nil
	}
	m.parsing = false
	if msg.err != nil {
		// The run overwrote the plan file but it is unreadable: any Plan pane
		// still showing no longer matches it, so apply must be blocked.
		m.markPlanStale()
		m.output.status = outFailed
		return m.withFlash("failed to read plan: "+errShort(msg.err), true, nil)
	}
	if planNoChanges(msg.graph) {
		// The no-op plan overwrote the plan file: an existing Plan pane would
		// show a diff that 'a' no longer applies, so retire it.
		m.retirePlanPane()
		m.output.open = false
		m.relayout()
		return m.withFlash("plan: no changes — infrastructure is up to date", false, nil)
	}
	m.plan = newPlanPane(msg.graph)
	m.planStale = false
	m.active = 2
	m.output.open = false
	if m.planDirty { // files changed while the run+parse were in flight
		m.markPlanStale()
	}
	m.relayout()
	if m.planStale {
		return m.withFlash("plan ready — but files changed during the run, plan is stale", false, nil)
	}
	return m.withFlash("plan ready — reviewing changes", false, nil)
}

// retirePlanPane drops the Plan tab and its stale flag (no-op without a plan),
// moving the active tab off the now-missing index.
func (m *model) retirePlanPane() {
	if m.plan == nil {
		return
	}
	m.plan = nil
	m.planStale = false
	if m.active >= m.tabCount() {
		m.active = 0
	}
}

// planNoChanges reports whether a plan proposes nothing (all change categories
// zero — reads and drift do not count).
func planNoChanges(g *tfplan.Graph) bool {
	s := g.Summary
	return s.Add == 0 && s.Change == 0 && s.Destroy == 0 && s.Replace == 0
}

// --- async results ----------------------------------------------------------

func (m model) onConfigLoaded(msg configLoadedMsg) (tea.Model, tea.Cmd) {
	m.config.setGraph(msg.graph, msg.err)
	m.relayout()
	return m, nil
}

func (m model) onStateLoaded(msg stateLoadedMsg) (tea.Model, tea.Cmd) {
	m.state.setState(msg.state, msg.err)
	if msg.state != nil && msg.state.TerraformVersion != "" {
		m.tfVersion = msg.state.TerraformVersion
	}
	m.relayout()
	return m, nil
}

func (m model) onConfigEdited(msg configEditedMsg) (tea.Model, tea.Cmd) {
	return m.withFlash("saved "+msg.addr+"."+msg.attr, false, reloadConfigCmd(m.dir))
}

// onWatchEvent reacts to a batched file change: root changes reload the config
// graph; any change invalidates an existing plan. NextEvent is always re-armed.
func (m model) onWatchEvent(msg tfwatch.ChangedMsg) (tea.Model, tea.Cmd) {
	var rearm tea.Cmd
	if m.watcher != nil {
		rearm = m.watcher.NextEvent()
	}
	rootFiles := rootFiles(msg.Event.Paths)
	hadPlan := m.plan != nil
	m.markPlanStale()
	m.planDirty = true // a plan in flight (run or parse) is now born stale

	if len(rootFiles) > 0 {
		return m.withFlash("reloaded ("+strings.Join(rootFiles, ", ")+")", false, batchNonNil(rearm, reloadConfigCmd(m.dir)))
	}
	if hadPlan {
		return m.withFlash("plan is stale — module files changed", false, rearm)
	}
	return m, rearm
}

func (m model) onTurnEvent(msg assistant.TurnMsg) (tea.Model, tea.Cmd) {
	if msg.Turn != m.turn {
		return m, nil
	}
	if !msg.Event.Done {
		m.output.append(msg.Event.Line)
		return m, m.turn.NextEvent()
	}
	name := m.turn.Agent.Name
	m.turn = nil
	if m.quitting {
		return m, tea.Quit
	}
	if msg.Event.Err != nil {
		m.output.status = outFailed
		return m.withFlash(name+" failed — see output", true, nil)
	}
	m.output.open = false
	m.relayout()
	return m.withFlash(name+" finished — config reloads as files change", false, nil)
}

func (m model) onSpinnerTick(msg spinner.TickMsg) (tea.Model, tea.Cmd) {
	if m.run == nil && m.turn == nil {
		return m, nil // nothing running: let the tick loop stop
	}
	var cmd tea.Cmd
	m.spinner, cmd = m.spinner.Update(msg)
	return m, cmd
}

// --- navigation & quit ------------------------------------------------------

func (m model) selectTab(i int) (tea.Model, tea.Cmd) {
	if i >= 0 && i < m.tabCount() {
		m.active = i
	}
	return m, nil
}

func (m model) cycleTab(delta int) (tea.Model, tea.Cmd) {
	n := m.tabCount()
	m.active = (m.active + delta + n) % n
	return m, nil
}

func (m model) handleEsc() (tea.Model, tea.Cmd) {
	if m.output.dismissable() {
		m.output.open = false
		m.relayout()
	}
	return m, nil
}

// tryQuit quits, confirming first while a plan/apply run is mid-flight (a
// second q within the window interrupts it and quits after its Done event).
func (m model) tryQuit() (tea.Model, tea.Cmd) {
	if m.run != nil && (m.run.Kind == tfrun.KindApply || m.run.Kind == tfrun.KindPlan) {
		if m.quitArmed {
			m.quitting = true
			m.cancel() // SIGINT via tfrun; quit on the Done event
			return m, nil
		}
		m.quitArmed = true
		m.quitID++
		return m.withFlash(string(m.run.Kind)+" running — press q again to interrupt and quit", true, quitDisarmCmd(m.quitID))
	}
	if m.turn != nil {
		m.cancel() // a claude turn holds no state lock; cancel and go
	}
	return m, tea.Quit
}

// markPlanStale disables apply and flags the Plan tab (no-op without a plan).
func (m *model) markPlanStale() {
	if m.plan != nil {
		m.planStale = true
		m.plan.stale = true
	}
}

// --- small helpers ----------------------------------------------------------

func (m model) busy() bool { return m.run != nil || m.turn != nil || m.parsing }

func (m model) busyMessage() string {
	if m.turn != nil {
		return m.turn.Agent.Name + " is working…"
	}
	return "terraform is running — wait for it to finish"
}

// withFlash posts a status-bar message, scheduling its own clear.
func (m model) withFlash(text string, isErr bool, extra tea.Cmd) (tea.Model, tea.Cmd) {
	m.flash, m.flashErr = text, isErr
	m.flashID++
	return m, batchNonNil(extra, flashClearCmd(m.flashID))
}

func flashClearCmd(id int) tea.Cmd {
	return tea.Tick(4*time.Second, func(time.Time) tea.Msg { return flashClearMsg{id: id} })
}

func quitDisarmCmd(id int) tea.Cmd {
	return tea.Tick(3*time.Second, func(time.Time) tea.Msg { return quitDisarmMsg{id: id} })
}

// batchNonNil batches the non-nil commands (tea.Batch(nil, x) is fine, but this
// keeps the common single-command path allocation-free).
func batchNonNil(a, b tea.Cmd) tea.Cmd {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	default:
		return tea.Batch(a, b)
	}
}

// rootFiles returns the paths that sit directly in the root dir (no separator).
func rootFiles(paths []string) []string {
	var out []string
	for _, p := range paths {
		if !strings.ContainsRune(p, filepath.Separator) {
			out = append(out, p)
		}
	}
	return out
}

// --- async commands ---------------------------------------------------------

func reloadConfigCmd(dir string) tea.Cmd {
	return func() tea.Msg {
		g, err := tfconfig.Load(dir)
		return configLoadedMsg{graph: g, err: err}
	}
}

func loadStateCmd(ctx context.Context, dir string) tea.Cmd {
	return func() tea.Msg {
		data, err := tfrun.ShowStateJSON(ctx, dir)
		if err != nil {
			return stateLoadedMsg{err: err}
		}
		st, err := tfstate.Parse(data)
		return stateLoadedMsg{state: st, err: err}
	}
}

// parsePlanCmd runs `terraform show -json` on the plan file and parses it. id
// stamps the result so onPlanParsed can drop a superseded parse.
func parsePlanCmd(ctx context.Context, dir, planFile string, id int) tea.Cmd {
	return func() tea.Msg {
		data, err := tfrun.ShowPlanJSON(ctx, dir, planFile)
		if err != nil {
			return planParsedMsg{err: err, id: id}
		}
		g, err := tfplan.Parse(data)
		return planParsedMsg{graph: g, err: err, id: id}
	}
}
