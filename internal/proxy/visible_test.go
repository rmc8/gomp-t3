package proxy

import (
	"encoding/json"
	"reflect"
	"testing"
)

func decodeLines(t *testing.T, lines []string) []any {
	t.Helper()
	out := make([]any, 0, len(lines))
	for _, line := range lines {
		var value any
		if err := json.Unmarshal([]byte(line), &value); err != nil {
			t.Fatalf("parse %q: %v", line, err)
		}
		out = append(out, value)
	}
	return out
}

func decodeLiteral(t *testing.T, lines ...string) []any {
	t.Helper()
	return decodeLines(t, lines)
}

func TestAsyncResultInstructionsStayOutOfChatAndHistory(t *testing.T) {
	h := newHarness(t, nil)
	job := `{"role":"custom","customType":"async-result","display":true,"content":"<system-notice>Background job has completed. Resume your work.</system-notice>"}`
	notice := `{"role":"custom","customType":"release-notes","display":true,"content":"Updated"}`
	reply := `{"role":"assistant","content":[{"type":"text","text":"Checks passed."}]}`

	h.sendChild(t, `{"type":"agent_start"}`)
	for _, typ := range []string{"message_start", "message_update", "message_end"} {
		h.sendChild(t, `{"type":"`+typ+`","message":`+job+`}`)
	}
	h.sendChild(t, `{"type":"message_end","message":`+notice+`}`)
	h.sendChild(t, `{"type":"extension_ui_request","method":"notify","message":"Saved"}`)
	h.sendChild(t, `{"type":"agent_end","messages":[`+job+`,`+reply+`]}`)
	for _, command := range []string{"get_messages", "get_messages_page"} {
		h.sendChild(t, `{"type":"response","command":"`+command+`","data":{"messages":[`+notice+`,`+job+`,`+reply+`]}}`)
	}
	// Unrelated history command passes through untouched.
	h.sendChild(t, `{"type":"response","command":"get_entries","data":{"messages":[`+job+`]}}`)
	// Plain text that merely mentions the literal passes through unchanged.
	h.sendChild(t, `{"type":"log","message":"mentions async-result without suppression"}`)

	want := decodeLiteral(t,
		`{"type":"agent_start"}`,
		`{"type":"message_end","message":`+notice+`}`,
		`{"type":"extension_ui_request","method":"notify","message":"Saved"}`,
		`{"type":"agent_end","messages":[`+reply+`]}`,
		`{"type":"response","command":"get_messages","data":{"messages":[`+notice+`,`+reply+`]}}`,
		`{"type":"response","command":"get_messages_page","data":{"messages":[`+notice+`,`+reply+`]}}`,
		`{"type":"response","command":"get_entries","data":{"messages":[`+job+`]}}`,
		`{"type":"log","message":"mentions async-result without suppression"}`,
	)
	waitUntil(t, "all expected frames", func() bool {
		return len(h.client.Lines()) >= len(want)
	})
	got := decodeLines(t, h.client.Lines())
	if !reflect.DeepEqual(got, want) {
		gotJSON, _ := json.MarshalIndent(got, "", "  ")
		wantJSON, _ := json.MarshalIndent(want, "", "  ")
		t.Fatalf("frames mismatch\ngot:  %s\nwant: %s", gotJSON, wantJSON)
	}
}

func TestAsyncResultFilterLeavesHistoryUnchangedWithoutMatches(t *testing.T) {
	h := newHarness(t, nil)
	line := `{"type":"response","command":"get_messages","data":{"messages":[{"role":"assistant","content":[{"type":"text","text":"hello async-result mention"}]}]}}`
	h.sendChild(t, line)
	waitUntil(t, "passthrough", func() bool { return len(h.client.Lines()) == 1 })
	if h.client.Lines()[0] != line {
		t.Fatalf("frame rewritten without async-result message: %q", h.client.Lines()[0])
	}
}
