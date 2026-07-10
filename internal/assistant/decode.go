package assistant

// decode.go answers: how does one claude stream-json line become human
// display lines? Defensive by design — the stream schema drifts between
// claude releases, and drift must never crash the bridge.

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"sort"
	"strings"
)

// decoded is one stream-json line's contribution to the display.
type decoded struct {
	Lines []string
	Done  bool  // the line was the final result event
	Err   error // non-nil when the result event reported an error
}

// contentBlock is one entry of an assistant message's content array.
type contentBlock struct {
	Type  string          `json:"type"`
	Text  string          `json:"text"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// decodeLine converts one JSONL line into zero or more display lines.
// Unknown "type" values decode to nothing (new event kinds appear between
// claude releases); lines that do not parse at all pass through raw.
func decodeLine(raw []byte) decoded {
	line := strings.TrimSpace(string(raw))
	if line == "" {
		return decoded{}
	}
	var probe struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal([]byte(line), &probe); err != nil || probe.Type == "" {
		return decoded{Lines: []string{line}}
	}
	switch probe.Type {
	case "assistant":
		return decodeAssistant([]byte(line))
	case "result":
		return decodeResult([]byte(line))
	case "system", "user":
		// Session bookkeeping and tool results: progress noise, not display
		// content — the tool_use line already told the user what is running.
		return decoded{}
	default:
		return decoded{}
	}
}

// decodeAssistant extracts display lines from an assistant message: text
// chunks verbatim, tool_use blocks as one-liners like "» Edit main.tf".
func decodeAssistant(raw []byte) decoded {
	var env struct {
		Message struct {
			Content []contentBlock `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return decoded{Lines: []string{string(raw)}}
	}
	var lines []string
	for _, b := range env.Message.Content {
		switch b.Type {
		case "text":
			lines = append(lines, splitDisplayText(b.Text)...)
		case "tool_use":
			if b.Name != "" {
				lines = append(lines, toolLine(b.Name, b.Input))
			}
		}
	}
	return decoded{Lines: lines}
}

// decodeResult handles the final result event: "done" on success, the error
// message on failure. Either way the turn is over.
func decodeResult(raw []byte) decoded {
	var env struct {
		Subtype string          `json:"subtype"`
		IsError bool            `json:"is_error"`
		Result  json.RawMessage `json:"result"` // a string today; guarded against drift
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return decoded{Lines: []string{string(raw)}}
	}
	if !env.IsError {
		return decoded{Lines: []string{"done"}, Done: true}
	}
	var msg string
	_ = json.Unmarshal(env.Result, &msg) // best effort; non-string results leave msg empty
	if msg == "" {
		msg = env.Subtype
	}
	if msg == "" {
		msg = "claude turn failed"
	}
	return decoded{Lines: splitDisplayText(msg), Done: true, Err: errors.New(msg)}
}

// splitDisplayText breaks a text chunk into single display lines — the
// output pane clips per line and must never receive embedded newlines.
func splitDisplayText(text string) []string {
	text = strings.TrimRight(text, "\n \t")
	if strings.TrimSpace(text) == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// toolLine renders a tool_use block as a one-liner, e.g. "» Edit main.tf" or
// "» Bash terraform fmt".
func toolLine(name string, input json.RawMessage) string {
	if target := toolTarget(input); target != "" {
		return "» " + name + " " + target
	}
	return "» " + name
}

// fileKeys name arguments that are filesystem paths (shown as their
// basename); textKeys name human-readable arguments (shown as a clipped
// first line). Checked in order: the artifact a tool touches beats how it
// touches it.
var (
	fileKeys = []string{"file_path", "path", "notebook_path", "filename", "file"}
	textKeys = []string{"command", "pattern", "query", "url", "prompt", "description"}
)

// toolTarget extracts the most human-meaningful argument of a tool's input:
// a well-known key first, then — for tools we have never seen — whichever
// string value looks most like a path.
func toolTarget(input json.RawMessage) string {
	var args map[string]any
	if err := json.Unmarshal(input, &args); err != nil {
		return ""
	}
	for _, k := range fileKeys {
		if s, ok := args[k].(string); ok && s != "" {
			return filepath.Base(strings.TrimRight(s, "/"))
		}
	}
	for _, k := range textKeys {
		if s, ok := args[k].(string); ok && s != "" {
			return clipLine(s)
		}
	}
	// Unknown tool: keys walked in sorted order so the pick is deterministic.
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	best, bestSeps := "", 0
	for _, k := range keys {
		s, ok := args[k].(string)
		if !ok || s == "" || strings.ContainsAny(s, " \t\n") {
			continue
		}
		if seps := strings.Count(s, "/"); seps > bestSeps {
			best, bestSeps = s, seps
		}
	}
	if best == "" {
		return ""
	}
	return filepath.Base(strings.TrimRight(best, "/"))
}

// clipLine reduces an argument value to one display-safe line.
func clipLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	const max = 60
	if r := []rune(s); len(r) > max {
		s = string(r[:max-1]) + "…"
	}
	return s
}
