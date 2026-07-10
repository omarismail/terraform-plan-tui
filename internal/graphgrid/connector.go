package graphgrid

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// colArrow colors the just-in-time dependency arrows drawn from the selection.
var colArrow = lipgloss.Color("#768390")

// gapConnector draws a vertical-rail connector across a column gap of width G.
// leftRows get a stub to the left edge, rightRows to the right edge, and rows in
// arrowRows end in a ▶ at the right edge. Returns cardsH styled strings of width G.
func gapConnector(G, cardsH int, leftRows, rightRows []int, arrowRows map[int]bool) []string {
	rail := G / 2
	leftSet := map[int]bool{}
	rightSet := map[int]bool{}
	ymin, ymax := 1<<30, -1
	note := func(y int) {
		if y < ymin {
			ymin = y
		}
		if y > ymax {
			ymax = y
		}
	}
	for _, y := range leftRows {
		leftSet[y] = true
		note(y)
	}
	for _, y := range rightRows {
		rightSet[y] = true
		note(y)
	}
	if ymax < 0 {
		return nil
	}

	style := lipgloss.NewStyle().Foreground(colArrow)
	blank := strings.Repeat(" ", G)
	lines := make([]string, cardsH)
	for y := 0; y < cardsH; y++ {
		if y < ymin || y > ymax {
			lines[y] = blank
			continue
		}
		run := []rune(blank)
		l, r := leftSet[y], rightSet[y]
		run[rail] = junctionChar(y > ymin, y < ymax, l, r)
		if l {
			for x := 0; x < rail; x++ {
				run[x] = '─'
			}
		}
		if r {
			for x := rail + 1; x < G; x++ {
				run[x] = '─'
			}
			if arrowRows[y] {
				run[G-1] = '▶'
			}
		}
		lines[y] = style.Render(string(run))
	}
	return lines
}

func junctionChar(up, down, left, right bool) rune {
	switch {
	case up && down && left && right:
		return '┼'
	case up && down && right:
		return '├'
	case up && down && left:
		return '┤'
	case down && left && right:
		return '┬'
	case up && left && right:
		return '┴'
	case up && down:
		return '│'
	case down && right:
		return '╭'
	case down && left:
		return '╮'
	case up && right:
		return '╰'
	case up && left:
		return '╯'
	case up || down:
		return '│'
	default:
		return '─'
	}
}
