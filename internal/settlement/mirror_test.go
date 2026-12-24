package settlement

import (
	"strings"
	"testing"

	"github.com/rmc8/gomp-t3/internal/notices"
)

func TestMirrorSessionLifecycle(t *testing.T) {
	tr := New()
	tr.HandleUpstreamFrame(`{"type": "prompt", "message": "run sleep 90 in background"}`)
	if res := tr.HandleDownstreamFrame(`{"type":"agent_start"}`); res.Handled {
		t.Fatal("agent_start should pass")
	}
	if res := tr.HandleDownstreamFrame(`{"type":"agent_end","isTerminal":false}`); res.Handled {
		t.Fatal("agent_end should pass")
	}
	pr := tr.HandleDownstreamFrame(`{"type":"prompt_result","status":"completed","agentInvoked":true,"sessionSettled":false}`)
	if !pr.Handled || !pr.Suppress || pr.Emit != "" {
		t.Fatalf("prompt_result = %+v", pr)
	}
	tr.HandleDownstreamFrame(`{"type":"agent_start"}`)
	if res := tr.HandleDownstreamFrame(`{"type":"agent_end","isTerminal":false}`); res.Handled {
		t.Fatal("wake agent_end should pass")
	}
	ss := tr.HandleDownstreamFrame(`{"type":"session_settled"}`)
	if parse(t, ss.Emit)["type"] != "agent_settled" {
		t.Fatalf("settle = %s", ss.Emit)
	}

	// clean foreground turn settles once from session_settled
	tr2 := New()
	tr2.HandleUpstreamFrame(`{"type": "prompt", "message": "hi"}`)
	tr2.HandleDownstreamFrame(`{"type":"agent_start"}`)
	if res := tr2.HandleDownstreamFrame(`{"type":"agent_end","isTerminal":true}`); res.Handled {
		t.Fatal("cycle end should pass")
	}
	pr2 := tr2.HandleDownstreamFrame(`{"type":"prompt_result","status":"completed","agentInvoked":true,"sessionSettled":true}`)
	if !pr2.Suppress || pr2.Emit != "" {
		t.Fatalf("pr2 = %+v", pr2)
	}
	if res := tr2.HandleDownstreamFrame(`{"type":"session_settled"}`); parse(t, res.Emit)["type"] != "agent_settled" {
		t.Fatal("settle missing")
	}
}

func TestAbortDuringActiveCycleAndIdle(t *testing.T) {
	tr := New()
	tr.HandleUpstreamFrame(`{"type": "prompt", "message": "long work"}`)
	tr.HandleDownstreamFrame(`{"type":"agent_start"}`)
	if res := tr.HandleUpstreamFrame(`{"type": "abort"}`); res != "" {
		t.Fatalf("active abort should not synth immediately: %q", res)
	}
	end := tr.HandleDownstreamFrame(`{"type":"agent_end","isTerminal":true}`)
	if !end.Handled {
		t.Fatal("active abort end should synthesize")
	}
	lines := strings.Split(strings.TrimSpace(end.Emit), "\n")
	if len(lines) != 2 || parse(t, lines[0])["type"] != "agent_end" {
		t.Fatalf("end emit = %q", end.Emit)
	}
	settled := parse(t, lines[1])
	if settled["type"] != "agent_settled" || settled["aborted"] != true {
		t.Fatalf("settled = %v", settled)
	}
	// Next turn clears abort flag.
	tr.HandleUpstreamFrame(`{"type": "prompt", "message": "retry"}`)
	tr.HandleDownstreamFrame(`{"type":"agent_start"}`)
	if res := tr.HandleDownstreamFrame(`{"type":"agent_end","isTerminal":true}`); res.Handled {
		t.Fatalf("new cycle should not settle: %+v", res)
	}

	// idle abort: paused run, no cycle
	idle := New()
	idle.HandleUpstreamFrame(`{"type": "prompt", "message": "start server"}`)
	idle.HandleDownstreamFrame(`{"type":"agent_start"}`)
	idle.HandleDownstreamFrame(`{"type":"agent_end","isTerminal":false}`)
	idle.HandleDownstreamFrame(`{"type":"prompt_result","status":"completed","agentInvoked":true,"sessionSettled":false}`)
	res := idle.HandleUpstreamFrame(`{"type": "abort"}`)
	if res == "" || parse(t, res)["aborted"] != true {
		t.Fatalf("idle abort settle = %q", res)
	}
}

func TestPromptResultFallback(t *testing.T) {
	tr := New()
	tr.HandleUpstreamFrame(`{"type": "prompt", "message": "attached mid-turn"}`)
	pr := tr.HandleDownstreamFrame(`{"type":"prompt_result","status":"completed","agentInvoked":true,"sessionSettled":true}`)
	if !pr.Handled || pr.Suppress {
		t.Fatalf("pr = %+v", pr)
	}
	if parse(t, pr.Emit)["type"] != "agent_settled" {
		t.Fatalf("pr emit = %q", pr.Emit)
	}
	tr2 := New()
	tr2.HandleUpstreamFrame(`{"type": "prompt", "message": "attached mid-turn, work pending"}`)
	pr2 := tr2.HandleDownstreamFrame(`{"type":"prompt_result","status":"completed","agentInvoked":true,"sessionSettled":false}`)
	if !pr2.Handled || !pr2.Suppress || pr2.Emit != "" {
		t.Fatalf("pr2 = %+v", pr2)
	}
	if res := tr2.HandleDownstreamFrame(`{"type":"session_settled"}`); parse(t, res.Emit)["type"] != "agent_settled" {
		t.Fatal("later settlement missing")
	}
	// agent_end without a prior agent_start passes through
	tr3 := New()
	if res := tr3.HandleDownstreamFrame(`{"type":"agent_end","isTerminal":true}`); res.Handled {
		t.Fatalf("agent_end without start handled: %+v", res)
	}
	// subagent_event embedding agent_end must not close the parent cycle
	tr4 := New()
	tr4.HandleUpstreamFrame(`{"type": "prompt", "message": "spawn"}`)
	tr4.HandleDownstreamFrame(`{"type":"agent_start"}`)
	if res := tr4.HandleDownstreamFrame(`{"type":"subagent_event","payload":{"parentToolCallId":"call_1","event":{"type":"agent_end"}}}`); res.Handled {
		t.Fatalf("subagent event handled: %+v", res)
	}
	if res := tr4.HandleDownstreamFrame(`{"type":"agent_end","isTerminal":false}`); res.Handled {
		t.Fatalf("real agent_end handled: %+v", res)
	}
}

func TestHoldOpenObservers(t *testing.T) {
	tr := New()
	var holds []notices.HoldOpenInfo
	tr.OnHoldOpen = func(info notices.HoldOpenInfo) { holds = append(holds, info) }
	tr.HandleUpstreamFrame(`{"type":"prompt","message":"run sleep 90 &"}`)
	tr.HandleDownstreamFrame(`{"type":"agent_start"}`)
	tr.HandleDownstreamFrame(`{"type":"agent_end","isTerminal":false}`)
	pr := tr.HandleDownstreamFrame(`{"type":"prompt_result","status":"completed","agentInvoked":true,"sessionSettled":false}`)
	if pr.Emit != "" {
		t.Fatal("hold observability altered settle suppression")
	}
	if len(holds) != 1 || holds[0].PendingSubagents != 0 || holds[0].CountAuthoritative {
		t.Fatalf("holds = %+v", holds)
	}

	tr2 := New()
	holds = nil
	tr2.OnHoldOpen = func(info notices.HoldOpenInfo) { holds = append(holds, info) }
	tr2.PendingSubagents = func() int { return 2 }
	tr2.HandleDownstreamFrame(`{"type":"prompt_result","status":"completed","agentInvoked":true,"sessionSettled":false}`)
	if len(holds) != 1 || holds[0].PendingSubagents != 2 || !holds[0].CountAuthoritative {
		t.Fatalf("holds2 = %+v", holds)
	}

	tr3 := New()
	holds = nil
	tr3.OnHoldOpen = func(info notices.HoldOpenInfo) { holds = append(holds, info) }
	tr3.HandleDownstreamFrame(`{"type":"response","command":"get_state","success":true,"data":{"isStreaming":false,"queuedMessageCount":0,"hasPendingAsyncWork":true}}`)
	if len(holds) != 1 || holds[0].PendingSubagents != 0 {
		t.Fatalf("get_state holds = %+v", holds)
	}
	tr3.HandleDownstreamFrame(`{"type":"response","command":"get_state","success":true,"data":{"isStreaming":false,"queuedMessageCount":0,"hasPendingAsyncWork":false}}`)
	if len(holds) != 1 {
		t.Fatalf("drained emitted hold: %+v", holds)
	}

	tr4 := New()
	holds = nil
	tr4.OnHoldOpen = func(info notices.HoldOpenInfo) { holds = append(holds, info) }
	tr4.HandleDownstreamFrame(`{"type":"prompt_result","status":"completed","agentInvoked":false,"sessionSettled":false}`)
	if len(holds) != 0 {
		t.Fatal("agentInvoked:false must not hold")
	}
}

func TestOnAbortOrdering(t *testing.T) {
	tr := New()
	var order []string
	tr.OnAbort = func() { order = append(order, "abort-sweep") }
	tr.OnHoldOpen = func(notices.HoldOpenInfo) { order = append(order, "hold") }
	result := tr.HandleUpstreamFrame(`{"type": "abort"}`)
	if len(order) != 1 || order[0] != "abort-sweep" {
		t.Fatalf("order = %v", order)
	}
	if result == "" || parse(t, result)["type"] != "agent_settled" {
		t.Fatalf("result = %q", result)
	}
	tr.HandleUpstreamFrame(`{"type": "prompt", "message": "x"}`)
	if len(order) != 1 {
		t.Fatal("non-abort fired sweep")
	}
	tr2 := New()
	sweeps := 0
	tr2.OnAbort = func() { sweeps++ }
	tr2.HandleUpstreamFrame(`{"type": "abort_and_prompt", "message": "redo"}`)
	if sweeps != 1 {
		t.Fatalf("abort_and_prompt sweeps = %d", sweeps)
	}
}
