package proxy

import (
	"strings"
	"testing"
)

func TestInterruptWithLiveSubagentsClosesCardThenCancels(t *testing.T) {
	h := newHarness(t, nil)
	h.sendClient(t, `{"type": "prompt", "message": "run the panel"}`)
	h.sendChild(t, `{"type":"agent_start"}`)
	h.sendChild(t, `{"type":"tool_execution_start","toolCallId":"call_1","toolName":"task","args":{}}`)
	waitUntil(t, "task start refresh", func() bool {
		for _, f := range h.childIn.JSON() {
			if f["type"] == "get_subagents" {
				return true
			}
		}
		return false
	})
	var refresh map[string]any
	for _, f := range h.childIn.JSON() {
		if f["type"] == "get_subagents" {
			refresh = f
		}
	}
	h.sendChild(t, `{"type":"response","id":"`+refresh["id"].(string)+`","command":"get_subagents","success":true,"data":{"subagents":[{"id":"c0","index":0,"agent":"red-team","status":"running","task":"Adversarial review","parentToolCallId":"call_1"}]}}`)
	waitUntil(t, "snapshot child rendered", func() bool {
		for _, f := range h.client.JSON() {
			if f["type"] == "tool_execution_update" && f["toolName"] == "task" {
				text := f["partialResult"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
				if strings.Contains(text, "red-team") {
					return true
				}
			}
		}
		return false
	})
	h.sendChild(t, `{"type":"subagent_lifecycle","payload":{"parentToolCallId":"call_1","id":"c1","index":1,"status":"running","agent":"security-reviewer"}}`)
	h.sendChild(t, `{"type":"subagent_lifecycle","payload":{"parentToolCallId":"call_1","id":"c2","index":2,"status":"running","agent":"repo-auditor"}}`)
	waitUntil(t, "all three children rendered", func() bool {
		for _, f := range h.client.JSON() {
			if f["type"] == "tool_execution_update" && f["toolName"] == "task" {
				text := f["partialResult"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
				if strings.Contains(text, "repo-auditor") {
					return true
				}
			}
		}
		return false
	})
	h.sendClient(t, `{"type": "abort"}`)
	waitUntil(t, "task card closed", func() bool {
		for _, f := range h.client.JSON() {
			if f["type"] == "tool_execution_end" && f["toolCallId"] == "call_1" {
				return true
			}
		}
		return false
	})
	frames := h.client.JSON()
	for _, f := range frames {
		if f["type"] == "agent_settled" {
			t.Fatal("active-cycle abort settled before agent_end")
		}
	}
	var endFrame map[string]any
	for _, f := range frames {
		if f["type"] == "tool_execution_end" && f["toolCallId"] == "call_1" {
			endFrame = f
		}
	}
	text := endFrame["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "3/3 done") || !strings.Contains(text, "3 failed/aborted") {
		t.Fatalf("end text = %q", text)
	}
	// Cancels precede the forwarded abort.
	childFrames := h.childIn.JSON()
	var cancels []string
	abortIdx := -1
	for i, f := range childFrames {
		if f["type"] == "cancel_subagent" {
			cancels = append(cancels, f["subagentId"].(string))
			if i > abortIdx && abortIdx != -1 {
				t.Fatal("cancel after abort")
			}
		}
		if f["type"] == "abort" {
			abortIdx = i
		}
	}
	if len(cancels) != 3 {
		t.Fatalf("cancels = %v", cancels)
	}
	if abortIdx == -1 {
		t.Fatal("abort not forwarded")
	}
	for i, f := range childFrames {
		if f["type"] == "cancel_subagent" && i > abortIdx {
			t.Fatal("cancel after abort")
		}
	}
	// Active cycle: agent_end settles; bridge-internal responses suppressed.
	h.sendChild(t, `{"type":"agent_end"}`)
	h.sendChild(t, `{"type":"response","id":"ompt3-sub-99","command":"cancel_subagent","success":true,"data":{"cancelled":true}}`)
	waitUntil(t, "aborted settle", func() bool {
		for _, f := range h.client.JSON() {
			if f["type"] == "agent_settled" && f["aborted"] == true {
				return true
			}
		}
		return false
	})
	frames = h.client.JSON()
	settles := 0
	ends := 0
	for _, f := range frames {
		if f["type"] == "agent_settled" {
			settles++
		}
		if f["type"] == "tool_execution_end" && f["toolCallId"] == "call_1" {
			ends++
		}
		if f["type"] == "response" && f["command"] == "cancel_subagent" {
			t.Fatal("bridge response leaked")
		}
	}
	if settles != 1 || ends != 1 {
		t.Fatalf("settles=%d ends=%d", settles, ends)
	}
}

func TestHoldOpenNoticeCountsSubagents(t *testing.T) {
	h := newHarness(t, nil)
	h.sendClient(t, `{"type": "prompt", "message": "spawn subagents"}`)
	h.sendChild(t, `{"type":"tool_execution_start","toolCallId":"call_x","toolName":"task","args":{}}`)
	h.sendChild(t, `{"type":"subagent_lifecycle","payload":{"parentToolCallId":"call_x","id":"sub1","index":0,"status":"running","agent":"scout"}}`)
	h.sendChild(t, `{"type":"subagent_lifecycle","payload":{"parentToolCallId":"call_x","id":"sub2","index":1,"status":"running","agent":"scout"}}`)
	h.sendChild(t, `{"type":"prompt_result","status":"completed","agentInvoked":true,"sessionSettled":false}`)
	waitUntil(t, "hold notice", func() bool {
		for _, f := range h.client.JSON() {
			if f["type"] == "extension_ui_request" && f["method"] == "notify" {
				return true
			}
		}
		return false
	})
	var notice map[string]any
	for _, f := range h.client.JSON() {
		if f["type"] == "extension_ui_request" && f["method"] == "notify" {
			notice = f
		}
	}
	if notice["message"] != "Run held open: 2 pending subagents" || notice["notifyType"] != "info" {
		t.Fatalf("notice = %v", notice)
	}
}

func TestConflictingParentCompletionBeforeSettle(t *testing.T) {
	h := newHarness(t, nil)
	h.sendClient(t, `{"type": "prompt", "message": "fleet"}`)
	h.sendChild(t, `{"type":"agent_start"}`)
	h.sendChild(t, `{"type":"tool_execution_start","toolCallId":"callA","toolName":"task","args":{}}`)
	h.sendChild(t, `{"type":"tool_execution_start","toolCallId":"callB","toolName":"task","args":{}}`)
	h.sendChild(t, `{"type":"subagent_lifecycle","payload":{"parentToolCallId":"callA","id":"kid","index":0,"status":"running","agent":"scout"}}`)
	h.sendChild(t, `{"type":"subagent_lifecycle","payload":{"parentToolCallId":"callB","id":"kid","index":0,"status":"completed"}}`)
	h.sendChild(t, `{"type":"agent_end"}`)
	h.sendChild(t, `{"type":"session_settled"}`)
	waitUntil(t, "settled", func() bool { return containsType(h.client.JSON(), "agent_settled") })
	frames := h.client.JSON()
	ownerIdx := -1
	settleIdx := -1
	for i, f := range frames {
		if f["type"] == "tool_execution_update" && f["toolCallId"] == "callA" {
			text := f["partialResult"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
			if text == "1/1 done" {
				ownerIdx = i
			}
		}
		if f["type"] == "agent_settled" {
			settleIdx = i
		}
		if f["type"] == "tool_execution_update" && f["toolCallId"] == "callB" {
			t.Fatal("status under conflicting parent B")
		}
	}
	if ownerIdx == -1 || settleIdx == -1 || ownerIdx > settleIdx {
		t.Fatalf("ownerIdx=%d settleIdx=%d", ownerIdx, settleIdx)
	}
}

// Ensure settlement/subagent constructors are wired by defaults when not
// injected (used only as compile-time coverage for the package integration).
