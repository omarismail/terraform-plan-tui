package workspace

import (
	"strings"
	"testing"

	"github.com/omarismail/terraform-plan-tui/internal/tfstate"
)

// multilineStateJSON is a one-resource state whose values carry embedded
// control whitespace (the user_data / policy-JSON shape).
const multilineStateJSON = `{"format_version":"1.0","values":{"root_module":{"resources":[
	{"address":"aws_instance.web","mode":"managed","type":"aws_instance","name":"web",
	 "values":{"user_data":"#!/bin/bash\napt-get update\r\n\tapt-get install -y nginx"},
	 "sensitive_values":{}}
]}}}`

func TestFormatValueFlattensControlWhitespace(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want string
	}{
		{"newlines become visible", "a\nb\r\nc\rd", "a⏎b⏎c⏎d"},
		{"tabs become spaces", "a\tb", "a b"},
		{"plain string unchanged", "ami-123", "ami-123"},
		{"nil", nil, "null"},
		{"bool", true, "true"},
		{"non-string with embedded newline", []any{"x\ny"}, "[x⏎y]"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := formatValue(c.in)
			if got != c.want {
				t.Errorf("formatValue(%#v) = %q, want %q", c.in, got, c.want)
			}
			if strings.ContainsAny(got, "\n\r\t") {
				t.Errorf("formatValue(%#v) = %q still contains control whitespace", c.in, got)
			}
		})
	}
}

func TestStateCardLinesAreSingleRows(t *testing.T) {
	// An expanded card's lines feed graphgrid's cardHeight == len(CardLines)+2
	// invariant, so no line may span more than one terminal row.
	st, err := tfstate.Parse([]byte(multilineStateJSON))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	p := newStatePane(newStyles())
	p.SetSize(120, 30)
	p.setState(st, nil)
	p.expanded["aws_instance.web"] = true

	lines := p.CardLines(stateNode{st.ByAddr["aws_instance.web"]}, false, 60)
	if len(lines) < 3 {
		t.Fatalf("expanded card has %d lines, want head + instance + value row", len(lines))
	}
	joined := strings.Join(lines, "|")
	for i, l := range lines {
		if strings.ContainsAny(l, "\n\r") {
			t.Errorf("CardLines[%d] spans multiple rows: %q", i, l)
		}
	}
	if !strings.Contains(plain(joined), "⏎") {
		t.Errorf("multi-line value's newlines not made visible:\n%s", plain(joined))
	}
}
