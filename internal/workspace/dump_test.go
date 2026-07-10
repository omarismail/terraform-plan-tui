package workspace

import (
	"fmt"
	"os"
	"testing"

	"github.com/omarismail/terraform-plan-tui/internal/tfrun"
)

// TestDumpVisual is a manual harness: `TFAITUI_DUMP=1 go test -run TestDumpVisual -v`
// prints the ANSI-stripped key screens so we can eyeball the layout. Each screen
// starts from a fresh model: panes are pointer types, so branching several
// screens off one model would let their state bleed together.
func TestDumpVisual(t *testing.T) {
	if os.Getenv("TFAITUI_DUMP") == "" {
		t.Skip("set TFAITUI_DUMP=1 to dump rendered screens")
	}
	stubTerraform(t)
	const w, h = 140, 36
	dir := absPath(t, basicDir)

	base := func() model {
		m := newTestModel(t, dir, w, h)
		m = update(m, configLoadedMsg{graph: mustLoadConfig(t, dir)})
		return update(m, stateLoadedMsg{state: mustParseState(t, absPath(t, "../tfstate/testdata/state.json"))})
	}
	dump := func(name string, m model) {
		fmt.Printf("\n========== %s (%dx%d) ==========\n", name, w, h)
		fmt.Println(plain(m.View()))
	}

	dump("config", base())
	dump("config-expanded", sendKeys(base(), "space"))
	dump("state", sendKeys(base(), "2", "space"))
	dump("plan-tab", installPlan(base(), mustParsePlan(t, absPath(t, "../../examples/simple/plan.json"))))

	// Output pane open (a run streaming).
	mr, _ := updateC(base(), keyMsg("v"))
	if mr.run != nil {
		mr, _ = updateC(mr, tfrun.EventMsg{Run: mr.run, Event: tfrun.Event{Line: "Refreshing state..."}})
		mr, _ = updateC(mr, tfrun.EventMsg{Run: mr.run, Event: tfrun.Event{Line: "Success! The configuration is valid."}})
	}
	dump("output-open", mr)

	// Edit overlay.
	me := base()
	me.config.selectAddr("var.app_name")
	dump("edit-overlay", sendKeys(me, "e"))

	// Help overlay.
	dump("help", sendKeys(base(), "?"))
}
