package workspace

import (
	"github.com/charmbracelet/lipgloss"

	"github.com/omarismail/terraform-plan-tui/internal/tfconfig"
)

// Palette. The neutral tiers mirror internal/ui/styles.go so the panes read as
// one product; each config Kind (and state Mode) carries a distinct hue and
// glyph so objects are identifiable at a glance.
var (
	colText   = lipgloss.Color("#C9D1D9")
	colDim    = lipgloss.Color("#6E7681")
	colFaint  = lipgloss.Color("#484F58")
	colHeader = lipgloss.Color("#79C0FF")

	colOK  = lipgloss.Color("#3FB950") // green — success flashes
	colErr = lipgloss.Color("#F85149") // red — failure flashes and errors

	// Kind hues for the Config pane.
	colVariable = lipgloss.Color("#39C5CF") // cyan
	colLocal    = lipgloss.Color("#58A6FF") // blue
	colData     = lipgloss.Color("#2DD4BF") // teal
	colResource = lipgloss.Color("#ADBAC7") // neutral accent
	colModule   = lipgloss.Color("#D2A8FF") // magenta
	colOutput   = lipgloss.Color("#E3B341") // yellow

	// Tab bar highlight for the active tab.
	colTabActiveBg = lipgloss.Color("#161B22")
)

// styles holds reusable lipgloss styles built once per model.
type styles struct {
	header lipgloss.Style
	text   lipgloss.Style
	dim    lipgloss.Style
	faint  lipgloss.Style
	title  lipgloss.Style // pane / output-pane titles

	tabActive   lipgloss.Style
	tabInactive lipgloss.Style

	flashOK  lipgloss.Style
	flashErr lipgloss.Style

	menuSel lipgloss.Style // selected row of the chat completion menu
}

// newStyles builds the shared style set.
func newStyles() styles {
	return styles{
		header:      lipgloss.NewStyle().Foreground(colHeader).Bold(true),
		text:        lipgloss.NewStyle().Foreground(colText),
		dim:         lipgloss.NewStyle().Foreground(colDim),
		faint:       lipgloss.NewStyle().Foreground(colFaint),
		title:       lipgloss.NewStyle().Foreground(colDim),
		tabActive:   lipgloss.NewStyle().Foreground(colText).Bold(true).Background(colTabActiveBg),
		tabInactive: lipgloss.NewStyle().Foreground(colDim),
		flashOK:     lipgloss.NewStyle().Foreground(colOK),
		flashErr:    lipgloss.NewStyle().Foreground(colErr),
		menuSel:     lipgloss.NewStyle().Foreground(colHeader).Bold(true).Background(colTabActiveBg),
	}
}

// configColor maps a config Kind to its border/glyph hue.
func configColor(k tfconfig.Kind) lipgloss.Color {
	switch k {
	case tfconfig.KindVariable:
		return colVariable
	case tfconfig.KindLocal:
		return colLocal
	case tfconfig.KindData:
		return colData
	case tfconfig.KindModule:
		return colModule
	case tfconfig.KindOutput:
		return colOutput
	default: // KindResource
		return colResource
	}
}

// configSymbol maps a config Kind to its single-character glyph.
func configSymbol(k tfconfig.Kind) string {
	switch k {
	case tfconfig.KindVariable:
		return "$"
	case tfconfig.KindLocal:
		return "="
	case tfconfig.KindData:
		return "?"
	case tfconfig.KindModule:
		return "M"
	case tfconfig.KindOutput:
		return ">"
	default: // KindResource
		return "#"
	}
}

// stateColor maps a state resource Mode to its hue: data sources read teal,
// managed resources take the neutral accent.
func stateColor(mode string) lipgloss.Color {
	if mode == "data" {
		return colData
	}
	return colResource
}

// stateSymbol maps a state resource Mode to its glyph.
func stateSymbol(mode string) string {
	if mode == "data" {
		return "?"
	}
	return "#"
}
