package subagent

import (
	"strings"
	"testing"
	"time"
)

func TestRefreshRequestAndSnapshots(t *testing.T) {
	b := New()
	b.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"call_9","toolName":"task","args":{}}`)
	req := b.RefreshRequest()
	if req == "" {
		t.Fatal("first request missing")
	}
	reqFrame := parseLine(t, req)
	if reqFrame["type"] != "get_subagents" || !strings.HasPrefix(reqFrame["id"].(string), "ompt3-sub-") {
		t.Fatalf("request = %v", reqFrame)
	}
	if b.RefreshRequest() != "" {
		t.Fatal("single-flight violated")
	}
	res := `{"type":"response","id":"ompt3-sub-1","command":"get_subagents","success":true,"data":{"subagents":[{"id":"ghost","index":0,"agent":"security-reviewer","status":"running","task":"Audit","parentToolCallId":"call_9","progress":{"resolvedModelIdentity":"zai/glm-5.3","lastIntent":"Reading src/proxy.js"}}]}}`
	parsed := parseLine(t, res)
	handled, emit := b.HandleBridgeResponse(parsed)
	if !handled {
		t.Fatal("bridge response not handled")
	}
	upd := parseLine(t, emit)
	if upd["type"] != "tool_execution_update" || upd["toolCallId"] != "call_9" {
		t.Fatalf("update = %v", upd)
	}
	text := upd["partialResult"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "security-reviewer") || !strings.Contains(text, "glm-5.3") || !strings.Contains(text, "Reading src/proxy.js") {
		t.Fatalf("text = %q", text)
	}
	// Identical snapshot: no re-emission.
	handled, emit = b.HandleBridgeResponse(parseLine(t, res))
	if !handled || emit != "" {
		t.Fatalf("identical snapshot emitted %q", emit)
	}
	// cancel_subagent response suppressed; foreign id unhandled.
	handled, emit = b.HandleBridgeResponse(parseLine(t, `{"type":"response","id":"ompt3-sub-7","command":"cancel_subagent","success":true,"data":{"cancelled":true}}`))
	if !handled || emit != "" {
		t.Fatalf("cancel resp = %v %q", handled, emit)
	}
	handled, _ = b.HandleBridgeResponse(parseLine(t, `{"type":"response","id":"req-42","command":"cancel_subagent","success":true}`))
	if handled {
		t.Fatal("foreign response handled")
	}
}

func TestSnapshotStaleExpiry(t *testing.T) {
	b := New()
	first := b.RefreshRequest()
	if first == "" {
		t.Fatal("first missing")
	}
	if b.RefreshRequest() != "" {
		t.Fatal("second should be single-flight")
	}
	b.refreshRequestedAt = b.refreshRequestedAt.Add(-b.refreshStale - time.Millisecond)
	b.lastRefreshAt = b.lastRefreshAt.Add(-b.refreshMinInterval - time.Millisecond)
	second := b.RefreshRequest()
	if second == "" {
		t.Fatal("stale pending not recoverable")
	}
	if parseLine(t, second)["id"] == parseLine(t, first)["id"] {
		t.Fatal("id reused")
	}
}

func TestAttributionRules(t *testing.T) {
	// Six concurrent calls: explicit parent trusted, parentless withheld.
	b := New()
	for i := 1; i <= 6; i++ {
		b.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"c` + itoa(i) + `","toolName":"task","args":{}}`)
	}
	explicit := b.HandleDownstreamFrame(`{"type":"subagent_progress","payload":{"parentToolCallId":"c3","progress":{"id":"x3","index":0,"status":"running"}}}`)
	if parseLine(t, explicit.Line)["toolCallId"] != "c3" {
		t.Fatal("explicit parent not trusted")
	}
	withheld := b.HandleDownstreamFrame(`{"type":"subagent_progress","payload":{"progress":{"id":"ghost","index":4,"status":"running"}}}`)
	if !withheld.Handled || withheld.Line != "" || !withheld.RefreshRequested {
		t.Fatalf("withheld = %+v", withheld)
	}
	if b.childRegistry["ghost"].ownerCallID != "" || !b.childRegistry["ghost"].live {
		t.Fatalf("ghost registry = %+v", b.childRegistry["ghost"])
	}
	for _, calls := range b.subagentsByCall {
		if _, ok := calls["ghost"]; ok {
			t.Fatal("ghost attached to a call")
		}
	}

	// Conflicting explicit parent withholds and reconciles.
	b2 := New()
	b2.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"callA","toolName":"task","args":{}}`)
	b2.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"callB","toolName":"task","args":{}}`)
	b2.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"callA","id":"kid","index":0,"status":"running","agent":"scout"}}`)
	conflict := b2.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"callB","id":"kid","index":0,"status":"running","agent":"scout"}}`)
	if conflict.Line != "" || !conflict.RefreshRequested || b2.childRegistry["kid"].ownerCallID != "callA" {
		t.Fatalf("conflict = %+v reg=%+v", conflict, b2.childRegistry["kid"])
	}
	completed := b2.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"callB","id":"kid","index":0,"status":"completed"}}`)
	owner := parseLine(t, completed.Line)
	if owner["toolCallId"] != "callA" {
		t.Fatalf("owner update = %v", owner)
	}
	if got := owner["partialResult"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string); got != "1/1 done" {
		t.Fatalf("owner text = %q", got)
	}
	if b2.childRegistry["kid"].hasStopReason {
		t.Fatal("completed child got a stop reason")
	}
	// conflicting tool-result observation still forwards while terminalizing owner
	b3 := New()
	b3.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"callA","toolName":"task","args":{}}`)
	b3.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"callB","toolName":"task","args":{}}`)
	b3.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"callA","id":"kid","index":0,"status":"running","agent":"scout"}}`)
	raw := `{"type":"tool_execution_update","toolCallId":"callB","toolName":"task","partialResult":{"content":[],"details":{"results":[{"id":"kid","index":0,"status":"completed","task":"T"}]}}}`
	res := b3.HandleDownstreamFrame(raw)
	lines := strings.Split(strings.TrimRight(res.Line, "\n"), "\n")
	if lines[0] != raw {
		t.Fatal("conflicting frame rewritten")
	}
	if len(lines) != 2 || parseLine(t, lines[1])["toolCallId"] != "callA" {
		t.Fatalf("owner line missing: %v", lines)
	}
	if !res.RefreshRequested {
		t.Fatal("reconciliation not requested")
	}
}

func TestAbortWindowProvenance(t *testing.T) {
	b := New()
	var cancels []map[string]any
	b.OnOmpLine = func(l string) { cancels = append(cancels, parseLine(t, l)) }
	b.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"call_1","toolName":"task","args":{}}`)
	toClient, toOmp := b.AbortSweep()
	if len(toOmp) != 0 || len(toClient) != 1 {
		t.Fatalf("sweep = %v %v", toClient, toOmp)
	}
	b.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"call_1","id":"late","index":0,"status":"running","agent":"straggler"}}`)
	if len(cancels) != 1 || cancels[0]["subagentId"] != "late" || b.childRegistry["late"].stopReason != "aborted" {
		t.Fatalf("window cancel = %v reg=%+v", cancels, b.childRegistry["late"])
	}

	b2 := New()
	var c2 []string
	b2.OnOmpLine = func(l string) { c2 = append(c2, parseLine(t, l)["subagentId"].(string)) }
	b2.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"old_call","toolName":"task","args":{}}`)
	b2.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"old_call","id":"old_kid","index":0,"status":"running","agent":"scout"}}`)
	b2.AbortSweep()
	b2.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"new_call","toolName":"task","args":{}}`)
	b2.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"new_call","id":"new_kid","index":0,"status":"running","agent":"worker"}}`)
	if len(c2) != 0 {
		t.Fatalf("new-call child window-cancelled: %v", c2)
	}
	if !b2.childRegistry["new_kid"].live {
		t.Fatal("new child not live")
	}
	b2.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"old_call","id":"old_kid2","index":0,"status":"running","agent":"scout"}}`)
	if len(c2) != 1 || c2[0] != "old_kid2" || b2.childRegistry["old_kid2"].stopReason != "aborted" {
		t.Fatalf("old straggler = %v", c2)
	}
	b2.DisarmAbort()
	b2.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"old_call","id":"old_kid3","index":0,"status":"running","agent":"scout"}}`)
	if len(c2) != 1 {
		t.Fatalf("disarmed window cancelled: %v", c2)
	}
}

func TestAdoptedCallsAndSteps(t *testing.T) {
	b := New()
	b.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"call_mid","id":"m1","index":0,"status":"running","agent":"scout"}}`)
	if b.PendingCount() != 1 || !b.adoptedCalls["call_mid"] || !b.taskCalls["call_mid"] {
		t.Fatalf("adoption: pending=%d adopted=%v tasks=%v", b.PendingCount(), b.adoptedCalls, b.taskCalls)
	}
	if res := b.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"id":"stray","index":0,"status":"running"}}`); res.Line != "" {
		t.Fatalf("adopted call captured parentless: %+v", res)
	}
	if b.childRegistry["stray"].ownerCallID != "" {
		t.Fatal("stray attributed")
	}

	// Two unseen calls keep their own children.
	b2 := New()
	b2.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"callX","id":"X1","index":0,"status":"running","agent":"scout"}}`)
	b2.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"callY","id":"Y1","index":0,"status":"running","agent":"auditor"}}`)
	if b2.childRegistry["X1"].ownerCallID != "callX" || b2.childRegistry["Y1"].ownerCallID != "callY" {
		t.Fatalf("owners = %q %q", b2.childRegistry["X1"].ownerCallID, b2.childRegistry["Y1"].ownerCallID)
	}
	toClient, toOmp := b2.AbortSweep()
	if len(toClient) != 0 || len(toOmp) != 2 {
		t.Fatalf("adopted sweep = %v %v", toClient, toOmp)
	}

	// Steps freeze.
	b3 := New()
	b3.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"call_1","toolName":"task","args":{}}`)
	b3.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"call_1","id":"a","index":0,"status":"running"}}`)
	b3.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"call_1","id":"b","index":0,"status":"running"}}`)
	b3.HandleDownstreamFrame(`{"type":"subagent_progress","payload":{"parentToolCallId":"call_1","progress":{"id":"c","status":"running"}}}`)
	steps := map[float64]bool{}
	for _, e := range b3.subagentsByCall["call_1"] {
		steps[e.step] = true
	}
	if len(steps) != 3 {
		t.Fatalf("steps = %v", steps)
	}
	b3.HandleDownstreamFrame(`{"type":"subagent_progress","payload":{"parentToolCallId":"call_1","progress":{"id":"a","index":99,"status":"running"}}}`)
	if b3.subagentsByCall["call_1"]["a"].step != 0 {
		t.Fatal("step renumbered")
	}
	if len(b3.subagentsByCall["call_1"]) != 3 {
		t.Fatal("duplicate child minted")
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}
