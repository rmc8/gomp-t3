package subagent

import (
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestToolRecordObservationAndPruning(t *testing.T) {
	b := New()
	b.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"call_1","toolName":"task","args":{}}`)
	raw := `{"type":"tool_execution_end","toolCallId":"call_1","toolName":"task","result":{"content":[],"details":{"progress":[{"index":0,"id":"S","agent":"scout","status":"completed","task":"Analyze"},{"index":1,"id":"L","agent":"task","status":"running","task":"Probe"},{"index":2,"id":"W","agent":"reviewer","status":"aborted","task":"Watch"},{"index":3,"id":"B","agent":"task","status":"failed","task":"Fail"}]}}}`
	res := b.HandleDownstreamFrame(raw)
	if strings.Split(res.Line, "\n")[0] != raw {
		t.Fatal("wire frame altered")
	}
	if b.childRegistry["S"].ownerCallID != "call_1" || !b.childRegistry["S"].finished {
		t.Fatalf("S registry = %+v", b.childRegistry["S"])
	}
	if !b.childRegistry["L"].live {
		t.Fatalf("L registry = %+v", b.childRegistry["L"])
	}
	if b.childRegistry["W"].stopReason != "aborted" || b.childRegistry["B"].stopReason != "error" {
		t.Fatalf("W/B registry = %+v %+v", b.childRegistry["W"], b.childRegistry["B"])
	}
	if b.PendingCount() != 0 {
		t.Fatalf("pendingCount after ended call = %d", b.PendingCount())
	}

	// A task call end without child details prunes the per-call map.
	bp := New()
	bp.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"call_p","toolName":"task","args":{}}`)
	bp.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"call_p","id":"c1","index":0,"status":"running"}}`)
	if bp.subagentsByCall["call_p"] == nil {
		t.Fatal("map missing before end")
	}
	bp.HandleDownstreamFrame(`{"type":"tool_execution_end","toolCallId":"call_p","toolName":"task","result":{"content":[{"type":"text","text":"done"}]}}`)
	if bp.subagentsByCall["call_p"] != nil {
		t.Fatal("map not pruned at call end")
	}

	// FR19: child only via tool result is swept.
	b2 := New()
	b2.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"call_t","toolName":"task","args":{}}`)
	b2.HandleDownstreamFrame(`{"type":"tool_execution_update","toolCallId":"call_t","toolName":"task","partialResult":{"content":[],"details":{"progress":[{"id":"solo","index":0,"status":"running","task":"T"}]}}}`)
	if b2.PendingCount() != 1 {
		t.Fatalf("pending = %d", b2.PendingCount())
	}
	toClient, toOmp := b2.AbortSweep()
	if len(toOmp) != 1 || parseLine(t, toOmp[0])["subagentId"] != "solo" {
		t.Fatalf("toOmp = %v", toOmp)
	}
	end := parseLine(t, toClient[0])
	if end["type"] != "tool_execution_end" || end["toolCallId"] != "call_t" {
		t.Fatalf("end = %v", end)
	}
	if !strings.Contains(end["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string), "interrupted") {
		t.Fatal("missing interrupted text")
	}
	if b2.PendingCount() != 0 {
		t.Fatal("pending after sweep")
	}
	c2, o2 := b2.AbortSweep()
	if len(c2) != 0 || len(o2) != 0 {
		t.Fatal("second sweep not a no-op")
	}
}

func TestTerminalStickiness(t *testing.T) {
	b := New()
	b.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"call_t","toolName":"task","args":{}}`)
	b.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"call_t","id":"kid","index":0,"status":"completed"}}`)
	b.HandleDownstreamFrame(`{"type":"tool_execution_update","toolCallId":"call_t","toolName":"task","partialResult":{"content":[],"details":{"progress":[{"id":"kid","index":0,"status":"running","task":"T"}]}}}`)
	if !b.subagentsByCall["call_t"]["kid"].finished || b.childRegistry["kid"].live {
		t.Fatal("stale running resurrected child")
	}
	toClient, toOmp := b.AbortSweep()
	if len(toOmp) != 0 {
		t.Fatalf("finished child cancelled: %v", toOmp)
	}
	end := parseLine(t, toClient[0])
	if !strings.Contains(end["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string), "1/1 done") {
		t.Fatal("terminal summary missing")
	}

	// First terminal flavor wins.
	b2 := New()
	b2.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"call_t","toolName":"task","args":{}}`)
	b2.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"call_t","id":"kid","index":0,"status":"failed","agent":"redteam"}}`)
	b2.HandleDownstreamFrame(`{"type":"tool_execution_update","toolCallId":"call_t","toolName":"task","partialResult":{"content":[],"details":{"progress":[{"id":"kid","index":0,"status":"completed","task":"T"}]}}}`)
	if b2.childRegistry["kid"].stopReason != "error" {
		t.Fatalf("error outcome erased: %q", b2.childRegistry["kid"].stopReason)
	}

	b3 := New()
	b3.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"call_t","toolName":"task","args":{}}`)
	b3.HandleDownstreamFrame(`{"type":"tool_execution_update","toolCallId":"call_t","toolName":"task","partialResult":{"content":[],"details":{"progress":[{"id":"kid","index":0,"status":"completed","task":"T"}]}}}`)
	b3.HandleDownstreamFrame(`{"type":"tool_execution_update","toolCallId":"call_t","toolName":"task","partialResult":{"content":[],"details":{"progress":[{"id":"kid","index":0,"status":"aborted","task":"T"}]}}}`)
	if b3.subagentsByCall["call_t"]["kid"].hasStopReason {
		t.Fatal("completed child was relabeled")
	}
}

func TestPendingCountAndSweep(t *testing.T) {
	b := New()
	b.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"call_1","toolName":"task","args":{}}`)
	b.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"call_1","id":"c1","index":0,"status":"running","agent":"scout"}}`)
	b.HandleDownstreamFrame(`{"type":"subagent_lifecycle","payload":{"parentToolCallId":"call_1","id":"c2","index":1,"status":"completed","agent":"reviewer"}}`)
	b.HandleDownstreamFrame(`{"type":"tool_execution_start","toolCallId":"call_2","toolName":"task","args":{}}`)
	b.HandleDownstreamFrame(`{"type":"subagent_progress","payload":{"parentToolCallId":"call_2","progress":{"id":"c3","index":0,"status":"running"}}}`)
	toClient, toOmp := b.AbortSweep()
	if len(toClient) != 2 {
		t.Fatalf("toClient len = %d", len(toClient))
	}
	ends := []map[string]any{parseLine(t, toClient[0]), parseLine(t, toClient[1])}
	if ends[0]["toolCallId"] != "call_1" || ends[1]["toolCallId"] != "call_2" {
		t.Fatalf("ends = %v", ends)
	}
	if !strings.Contains(ends[0]["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string), "1 failed/aborted") {
		t.Fatal("failed count missing")
	}
	if b.childRegistry["c2"].hasStopReason {
		t.Fatal("completed child relabeled")
	}
	var ids []string
	for _, l := range toOmp {
		f := parseLine(t, l)
		if f["type"] != "cancel_subagent" || !strings.HasPrefix(f["id"].(string), "ompt3-sub-") {
			t.Fatalf("cancel frame = %v", f)
		}
		ids = append(ids, f["subagentId"].(string))
	}
	sort.Strings(ids)
	if !reflect.DeepEqual(ids, []string{"c1", "c3"}) {
		t.Fatalf("cancelled = %v", ids)
	}
	if b.PendingCount() != 0 {
		t.Fatal("pending after sweep")
	}
	c2, o2 := b.AbortSweep()
	if len(c2) != 0 || len(o2) != 0 {
		t.Fatal("second sweep not a no-op")
	}
}
