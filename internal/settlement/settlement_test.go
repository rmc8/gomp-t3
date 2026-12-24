package settlement

import (
	"encoding/json"
	"strings"
	"testing"
)

func parse(t *testing.T, line string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &m); err != nil {
		t.Fatalf("parse %q: %v", line, err)
	}
	return m
}

func TestSessionSettledTranslation(t *testing.T) {
	tr := New()
	tr.HandleUpstreamFrame(`{"type": "prompt", "message": "hello"}`)
	pr := tr.HandleDownstreamFrame(`{"type": "prompt_result", "status": "completed"}`)
	if !pr.Handled || !pr.Suppress || tr.LastPromptStatus != "completed" {
		t.Fatalf("prompt_result = %+v status=%q", pr, tr.LastPromptStatus)
	}
	ss := tr.HandleDownstreamFrame(`{"type": "session_settled"}`)
	if !ss.Handled || ss.Suppress {
		t.Fatalf("session_settled = %+v", ss)
	}
	emitted := parse(t, ss.Emit)
	if emitted["type"] != "agent_settled" || emitted["aborted"] != false {
		t.Fatalf("emitted = %v", emitted)
	}
}

func TestAbortedTurn(t *testing.T) {
	tr := New()
	tr.HandleUpstreamFrame(`{"type": "abort"}`)
	if tr.LastPromptStatus != "aborted" {
		t.Fatalf("status = %q", tr.LastPromptStatus)
	}
	tr.HandleDownstreamFrame(`{"type": "prompt_result", "status": "aborted"}`)
	ss := tr.HandleDownstreamFrame(`{"type": "session_settled"}`)
	if parse(t, ss.Emit)["aborted"] != true {
		t.Fatalf("emit = %s", ss.Emit)
	}
	tr2 := New()
	tr2.HandleUpstreamFrame(`{"type": "prompt", "message": "test"}`)
	tr2.HandleDownstreamFrame(`{"type": "prompt_result", "status": "aborted"}`)
	ss2 := tr2.HandleDownstreamFrame(`{"type": "session_settled"}`)
	if parse(t, ss2.Emit)["aborted"] != true {
		t.Fatalf("emit2 = %s", ss2.Emit)
	}
	tr3 := New()
	tr3.HandleUpstreamFrame(`{"type": "prompt", "message": "hello"}`)
	tr3.HandleUpstreamFrame(`{"type": "abort_and_prompt", "message": "redo"}`)
	if tr3.LastPromptStatus != "aborted" {
		t.Fatalf("abort_and_prompt status = %q", tr3.LastPromptStatus)
	}
}

func TestPassthroughAndSuppression(t *testing.T) {
	tr := New()
	if res := tr.HandleDownstreamFrame(`{"type": "message_update", "text_delta": "Hello world"}`); res.Handled {
		t.Fatal("message_update should pass")
	}
	if res := tr.HandleDownstreamFrame(`{"type": "advisor_cost_changed", "cost": 0.001}`); !res.Handled || !res.Suppress {
		t.Fatalf("advisor = %+v", res)
	}
}

func TestAutoCompactionMapping(t *testing.T) {
	tr := New()
	start := tr.HandleDownstreamFrame(`{"type":"auto_compaction_start"}`)
	if !start.Handled || !start.Suppress || start.Emit != "" {
		t.Fatalf("start = %+v", start)
	}
	end := tr.HandleDownstreamFrame(`{"type":"auto_compaction_end","result":{"summary":"s","tokensBefore":100,"estimatedTokensAfter":50},"willRetry":false}`)
	if !end.Handled {
		t.Fatal("end not handled")
	}
	lines := strings.Split(strings.TrimSpace(end.Emit), "\n")
	if len(lines) != 2 {
		t.Fatalf("lines = %q", end.Emit)
	}
	if parse(t, lines[0])["type"] != "compaction_start" || parse(t, lines[1])["type"] != "compaction_end" {
		t.Fatalf("lines = %q", lines)
	}
	ep := parse(t, lines[1])
	result := ep["result"].(map[string]any)
	if result["tokensBefore"] != float64(100) || ep["willRetry"] != false {
		t.Fatalf("end = %v", ep)
	}

	// skipped pair fully suppressed
	tr2 := New()
	tr2.HandleDownstreamFrame(`{"type":"auto_compaction_start","reason":"overflow","action":"shake"}`)
	sk := tr2.HandleDownstreamFrame(`{"type":"auto_compaction_end","action":"shake","aborted":false,"willRetry":false,"skipped":true,"errorMessage":"x"}`)
	if !sk.Handled || !sk.Suppress || sk.Emit != "" {
		t.Fatalf("skipped = %+v", sk)
	}
	// successful pair
	tr3 := New()
	tr3.HandleDownstreamFrame(`{"type":"auto_compaction_start","reason":"threshold","action":"context-full"}`)
	ok := tr3.HandleDownstreamFrame(`{"type":"auto_compaction_end","action":"context-full","result":{"summary":"Compacted.","tokensBefore":9000},"aborted":false,"willRetry":false}`)
	lines3 := strings.Split(strings.TrimSpace(ok.Emit), "\n")
	if parse(t, lines3[0])["type"] != "compaction_start" || parse(t, lines3[1])["type"] != "compaction_end" {
		t.Fatalf("ok = %q", ok.Emit)
	}
	if parse(t, lines3[1])["result"].(map[string]any)["summary"] != "Compacted." {
		t.Fatalf("summary missing")
	}
	// aborted pair
	tr4 := New()
	tr4.HandleDownstreamFrame(`{"type":"auto_compaction_start","reason":"overflow","action":"context-full"}`)
	ab := tr4.HandleDownstreamFrame(`{"type":"auto_compaction_end","action":"context-full","result":null,"aborted":true,"willRetry":false}`)
	if !ab.Handled || !strings.Contains(ab.Emit, "compaction_start") {
		t.Fatalf("aborted = %+v", ab)
	}
	if parse(t, strings.Split(strings.TrimSpace(ab.Emit), "\n")[1])["aborted"] != true {
		t.Fatalf("aborted end = %s", ab.Emit)
	}
	// end without start
	tr5 := New()
	only := tr5.HandleDownstreamFrame(`{"type":"auto_compaction_end","action":"context-full","aborted":false,"willRetry":false,"errorMessage":"provider exploded"}`)
	if only.Handled != true || parse(t, only.Emit)["errorMessage"] != "provider exploded" {
		t.Fatalf("only end = %+v", only)
	}
	// stranded start dropped by agent_start
	tr6 := New()
	tr6.HandleDownstreamFrame(`{"type":"auto_compaction_start","reason":"overflow","action":"shake"}`)
	tr6.HandleDownstreamFrame(`{"type":"agent_start"}`)
	res6 := tr6.HandleDownstreamFrame(`{"type":"auto_compaction_end","action":"shake","result":{"summary":"Compacted.","tokensBefore":3000},"aborted":false,"willRetry":false}`)
	types6 := []string{}
	for _, l := range strings.Split(strings.TrimSpace(res6.Emit), "\n") {
		types6 = append(types6, parse(t, l)["type"].(string))
	}
	if len(types6) != 1 || types6[0] != "compaction_end" {
		t.Fatalf("types after agent_start = %v", types6)
	}
	// stranded start dropped by upstream abort
	tr7 := New()
	tr7.HandleDownstreamFrame(`{"type":"auto_compaction_start"}`)
	tr7.HandleUpstreamFrame(`{"type":"abort"}`)
	res7 := tr7.HandleDownstreamFrame(`{"type":"auto_compaction_end","result":{"summary":"Compacted."},"aborted":false,"willRetry":false}`)
	if strings.Contains(res7.Emit, "compaction_start") {
		t.Fatalf("stale start paired: %s", res7.Emit)
	}
}

func TestGetStatePendingAlias(t *testing.T) {
	tr := New()
	res := tr.HandleDownstreamFrame(`{"type":"response","command":"get_state","success":true,"data":{"isStreaming":false,"queuedMessageCount":2}}`)
	if !res.Handled || res.Emit == "" {
		t.Fatalf("res = %+v", res)
	}
	parsed := parse(t, res.Emit)
	data := parsed["data"].(map[string]any)
	if data["pendingMessageCount"] != float64(2) || data["queuedMessageCount"] != float64(2) {
		t.Fatalf("data = %v", data)
	}
	busy := tr.HandleDownstreamFrame(`{"type":"response","command":"get_state","success":true,"data":{"isStreaming":false,"queuedMessageCount":0,"hasPendingAsyncWork":true}}`)
	bdata := parse(t, busy.Emit)["data"].(map[string]any)
	if bdata["pendingMessageCount"] != float64(1) || bdata["hasPendingAsyncWork"] != true {
		t.Fatalf("busy data = %v", bdata)
	}
	drained := tr.HandleDownstreamFrame(`{"type":"response","command":"get_state","success":true,"data":{"isStreaming":false,"queuedMessageCount":0,"hasPendingAsyncWork":false}}`)
	if parse(t, drained.Emit)["data"].(map[string]any)["pendingMessageCount"] != float64(0) {
		t.Fatalf("drained = %s", drained.Emit)
	}
	pass := tr.HandleDownstreamFrame(`{"type":"response","command":"get_state","success":false,"error":"x"}`)
	if pass.Handled {
		t.Fatalf("failed get_state handled: %+v", pass)
	}
}
