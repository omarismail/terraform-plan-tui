package assistant

import (
	"reflect"
	"strings"
	"testing"
)

func TestDecodeLine(t *testing.T) {
	tests := []struct {
		name        string
		line        string
		lines       []string
		done        bool
		errContains string // "" means Err must be nil
	}{
		{
			name:  "assistant text",
			line:  `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Adding the bucket now."}]}}`,
			lines: []string{"Adding the bucket now."},
		},
		{
			name:  "multiline text splits into display lines",
			line:  `{"type":"assistant","message":{"content":[{"type":"text","text":"line one\nline two\n"}]}}`,
			lines: []string{"line one", "line two"},
		},
		{
			name: "empty text chunk",
			line: `{"type":"assistant","message":{"content":[{"type":"text","text":"  \n"}]}}`,
		},
		{
			name:  "tool_use with file path shows basename",
			line:  `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Edit","input":{"file_path":"/work/proj/main.tf","old_string":"a","new_string":"b"}}]}}`,
			lines: []string{"» Edit main.tf"},
		},
		{
			name:  "tool_use with command shows the command",
			line:  `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t2","name":"Bash","input":{"command":"terraform fmt -recursive","description":"format"}}]}}`,
			lines: []string{"» Bash terraform fmt -recursive"},
		},
		{
			name:  "tool_use multiline command clipped to first line",
			line:  `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"terraform fmt\necho done"}}]}}`,
			lines: []string{"» Bash terraform fmt"},
		},
		{
			name:  "tool_use with no usable input",
			line:  `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"TodoWrite","input":{"todos":[1,2]}}]}}`,
			lines: []string{"» TodoWrite"},
		},
		{
			name:  "tool_use unknown tool picks the most path-like value",
			line:  `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Custom","input":{"zz":"modules/vpc/main.tf","aa":"two words"}}]}}`,
			lines: []string{"» Custom main.tf"},
		},
		{
			name:  "mixed text and tool_use in one message",
			line:  `{"type":"assistant","message":{"content":[{"type":"text","text":"Formatting."},{"type":"tool_use","name":"Bash","input":{"command":"terraform fmt"}}]}}`,
			lines: []string{"Formatting.", "» Bash terraform fmt"},
		},
		{
			name: "thinking blocks are silent",
			line: `{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"hmm"}]}}`,
		},
		{
			name: "user tool_result is silent",
			line: `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]}}`,
		},
		{
			name: "system init is silent",
			line: `{"type":"system","subtype":"init","session_id":"abc","tools":["Edit"]}`,
		},
		{
			name: "unknown type is silent",
			line: `{"type":"brand_new_event","payload":{"x":1}}`,
		},
		{
			name:  "junk passes through raw",
			line:  "this is not json",
			lines: []string{"this is not json"},
		},
		{
			name:  "json without a type passes through raw",
			line:  `{"foo":1}`,
			lines: []string{`{"foo":1}`},
		},
		{
			name: "blank line is dropped",
			line: "   ",
		},
		{
			name:  "result success",
			line:  `{"type":"result","subtype":"success","is_error":false,"duration_ms":42,"result":"Added the bucket."}`,
			lines: []string{"done"},
			done:  true,
		},
		{
			name:        "result error shows the message",
			line:        `{"type":"result","subtype":"error_during_execution","is_error":true,"result":"credentials expired"}`,
			lines:       []string{"credentials expired"},
			done:        true,
			errContains: "credentials expired",
		},
		{
			name:        "result error without message falls back to subtype",
			line:        `{"type":"result","subtype":"error_max_turns","is_error":true}`,
			lines:       []string{"error_max_turns"},
			done:        true,
			errContains: "error_max_turns",
		},
		{
			name:        "result error with non-string result stays defensive",
			line:        `{"type":"result","subtype":"error_during_execution","is_error":true,"result":{"nested":true}}`,
			lines:       []string{"error_during_execution"},
			done:        true,
			errContains: "error_during_execution",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := decodeLine([]byte(tc.line))
			if !reflect.DeepEqual(got.Lines, tc.lines) {
				t.Errorf("Lines = %q, want %q", got.Lines, tc.lines)
			}
			if got.Done != tc.done {
				t.Errorf("Done = %v, want %v", got.Done, tc.done)
			}
			if tc.errContains == "" {
				if got.Err != nil {
					t.Errorf("Err = %v, want nil", got.Err)
				}
			} else if got.Err == nil || !strings.Contains(got.Err.Error(), tc.errContains) {
				t.Errorf("Err = %v, want it to contain %q", got.Err, tc.errContains)
			}
		})
	}
}
