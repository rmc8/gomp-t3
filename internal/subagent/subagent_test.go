package subagent

import (
	"encoding/json"
	"strings"
	"testing"
)

func statusOf(t *testing.T, res DownstreamResult) string {
	t.Helper()
	var frame map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(res.Line)), &frame); err != nil {
		t.Fatalf("parse %q: %v", res.Line, err)
	}
	pr := frame["partialResult"].(map[string]any)
	content := pr["content"].([]any)
	return content[0].(map[string]any)["text"].(string)
}

func parseLine(t *testing.T, line string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(line), &m); err != nil {
		t.Fatalf("parse %q: %v", line, err)
	}
	return m
}

func TestTaskFramesPassThroughByteIdentical(t *testing.T) {
	b := New()
	raw := `{"type":"tool_execution_start","toolCallId":"call_1","toolName":"task","args":{"prompt":"Investigate bug"}}`
	res := b.HandleDownstreamFrame(raw)
	if !res.Handled || res.Line != raw+"\n" {
		t.Fatalf("start passthrough = %q handled=%v", res.Line, res.Handled)
	}
	rawEnd := `{"type":"tool_execution_end","toolCallId":"call_1","toolName":"task","result":{"content":[],"details":{"progress":[{"index":0,"id":"A","status":"completed"}]}}}`
	resEnd := b.HandleDownstreamFrame(rawEnd)
	lines := strings.Split(strings.TrimRight(resEnd.Line, "\n"), "\n")
	if lines[0] != rawEnd || len(lines) > 2 {
		t.Fatalf("end passthrough lines = %v", lines)
	}
	// Non-task tool frames pass unhandled.
	if res := b.HandleDownstreamFrame(`{"type":"tool_execution_end","toolCallId":"c3","toolName":"bash","result":{"details":{"results":[]}}}`); res.Handled {
		t.Fatal("bash tool handled")
	}
	if res := b.HandleDownstreamFrame(`log: someone said "tool":"task" out loud`); res.Handled {
		t.Fatal("non-json handled")
	}
	if res := b.HandleDownstreamFrame(`{"type":"message_update","text_delta":"Hello"}`); res.Handled {
		t.Fatal("unrelated frame handled")
	}
	if res := b.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":`); res.Handled {
		t.Fatal("malformed consumed family handled")
	}
}

func TestSubagentFramesSynthesizeStatusLine(t *testing.T) {
	b := New()
	b.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"call_9","toolName":"task","args":{}}`)
	lc := b.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"id":"EchoHi","agent":"task","parentToolCallId":"call_9","status":"started","index":0}}`)
	if !lc.Handled {
		t.Fatal("lifecycle not handled")
	}
	upd := parseLine(t, lc.Line)
	if upd["type"] != "tool_execution_update" || upd["toolCallId"] != "call_9" || upd["toolName"] != "task" {
		t.Fatalf("update = %v", upd)
	}
	if got := statusOf(t, lc); got != "0/1 done · running: EchoHi" {
		t.Fatalf("status = %q", got)
	}
	pg := b.HandleDownstreamFrame(`{"type":"subagent_progress","payload":{"index":0,"agent":"task","parentToolCallId":"call_9","task":"Say hi","progress":{"index":0,"id":"EchoHi","agent":"task","status":"running","task":"Say hi","recentOutput":"working on it","resolvedModelIdentity":"zai/glm-5.3-flash"}}}`)
	text := statusOf(t, pg)
	if !strings.Contains(text, "EchoHi (glm-5.3-flash)") || !strings.Contains(text, "working on it") {
		t.Fatalf("progress status = %q", text)
	}
	ev := b.HandleDownstreamFrame(`{"type":"subagent_event","payload":{"id":"EchoHi","parentToolCallId":"call_9","event":{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"final answer text"}]}}}}`)
	if got := statusOf(t, ev); !strings.Contains(got, "final answer text") {
		t.Fatalf("event status = %q", got)
	}
	done := b.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"id":"EchoHi","agent":"task","parentToolCallId":"call_9","status":"completed","index":0}}`)
	if got := statusOf(t, done); got != "1/1 done" {
		t.Fatalf("done status = %q", got)
	}
}

func TestStatusLineOrderingAndOrphans(t *testing.T) {
	b := New()
	orphan := b.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"id":"X","status":"started"}}`)
	if !orphan.Handled || orphan.Line != "" {
		t.Fatalf("orphan = %+v", orphan)
	}
	b.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"c1","toolName":"task","args":{}}`)
	_ = b.HandleDownstreamFrame(`{"type":"subagent_progress","payload":{"index":1,"agent":"task","parentToolCallId":"c1","task":"B","progress":{"index":1,"id":"b2","status":"running","task":"B"}}}`)
	a1 := b.HandleDownstreamFrame(`{"type":"subagent_progress","payload":{"index":0,"agent":"task","parentToolCallId":"c1","task":"A","progress":{"index":0,"id":"a1","status":"running","task":"A"}}}`)
	text := statusOf(t, a1)
	if strings.Index(text, "a1") >= strings.Index(text, "b2") {
		t.Fatalf("order = %q", text)
	}
}

func TestReParentingAndTerminalMapping(t *testing.T) {
	b := New()
	b.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"call_task1","toolName":"task","args":{}}`)
	b.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"call_task1","id":"child1","index":0,"status":"running"}}`)
	b.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"call_bash1","toolName":"bash","args":{}}`)
	b.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"call_wait1","toolName":"wait","args":{}}`)
	res := b.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"call_wait1","id":"child1","index":0,"status":"completed","agent":"CardProbe"}}`)
	if parseLine(t, res.Line)["toolCallId"] != "call_task1" {
		t.Fatalf("reparented = %q", res.Line)
	}
	res2 := b.HandleDownstreamFrame(`{"type":"subagent_progress","payload":{"progress":{"id":"child1","index":0,"status":"running","recentOutput":"step 2..."}}}`)
	if parseLine(t, res2.Line)["toolCallId"] != "call_task1" {
		t.Fatalf("parentless = %q", res2.Line)
	}
	// Completed child stays finished after the stale running progress.
	if !b.subagentsByCall["call_task1"]["child1"].finished {
		t.Fatal("stale progress un-finished child")
	}

	b2 := New()
	b2.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"call_1","toolName":"task","args":{}}`)
	failed := b2.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"call_1","id":"c1","index":0,"status":"failed","agent":"redteam"}}`)
	if got := statusOf(t, failed); !strings.Contains(got, "1 failed/aborted") {
		t.Fatalf("failed status = %q", got)
	}
	if b2.childRegistry["c1"].stopReason != "error" {
		t.Fatalf("stopReason = %q", b2.childRegistry["c1"].stopReason)
	}
}
