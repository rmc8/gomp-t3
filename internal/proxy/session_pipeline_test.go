package proxy

import (
	"strings"
	"testing"
)

func TestSessionMirrorHoldOpenAndSettle(t *testing.T) {
	h := newHarness(t, nil)
	h.sendClient(t, `{"id":1,"type":"prompt","message":"start sleep 90 in background"}`)
	h.sendChild(t, `{"type":"agent_start"}`)
	h.sendChild(t, `{"type":"message_update","assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"Backgrounded as job bg_1."}}`)
	h.sendChild(t, `{"type":"tool_execution_start","toolCallId":"call_bg1","toolName":"bash","args":{"command":"sleep 90"}}`)
	h.sendChild(t, `{"type":"tool_execution_end","toolCallId":"call_bg1"}`)
	h.sendChild(t, `{"type":"agent_end","isTerminal":false}`)
	h.sendChild(t, `{"type":"prompt_result","status":"completed","agentInvoked":true,"sessionSettled":false}`)
	h.sendChild(t, `{"id":10,"type":"response","command":"get_state","success":true,"data":{"isStreaming":false,"queuedMessageCount":0,"hasPendingAsyncWork":true}}`)
	waitUntil(t, "get_state response", func() bool {
		for _, f := range h.client.JSON() {
			if f["type"] == "response" && f["command"] == "get_state" {
				return true
			}
		}
		return false
	})
	frames := h.client.JSON()
	if containsType(frames, "agent_settled") {
		t.Fatal("settled at cycle boundary with pending work")
	}
	if containsType(frames, "prompt_result") || containsType(frames, "session_settled") {
		t.Fatal("suppressed frame leaked")
	}
	for _, f := range frames {
		if f["type"] == "response" && f["command"] == "get_state" {
			data := f["data"].(map[string]any)
			if data["pendingMessageCount"] != float64(1) {
				t.Fatalf("pendingMessageCount = %v", data["pendingMessageCount"])
			}
		}
	}
	// Hold-open notice emitted once and not duplicated by state probe.
	notices := 0
	for _, f := range frames {
		if f["type"] == "extension_ui_request" && f["method"] == "notify" && strings.HasPrefix(f["message"].(string), "Run held open:") {
			notices++
		}
	}
	if notices != 1 {
		t.Fatalf("hold notices = %d frames=%v", notices, typesOf(frames))
	}
	// Steer reply still must not settle.
	h.sendClient(t, `{"id":2,"type":"prompt","message":"Done?","streamingBehavior":"steer"}`)
	h.sendChild(t, `{"type":"agent_start"}`)
	h.sendChild(t, `{"type":"message_update","assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"Yes, done."}}`)
	h.sendChild(t, `{"type":"agent_end","isTerminal":false}`)
	// Wake cycle drains and settles exactly once.
	h.sendChild(t, `{"type":"agent_start"}`)
	h.sendChild(t, `{"type":"message_update","assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"Job bg_1 finished."}}`)
	h.sendChild(t, `{"type":"agent_end","isTerminal":true}`)
	h.sendChild(t, `{"type":"session_settled"}`)
	waitUntil(t, "settle on drain", func() bool { return containsType(h.client.JSON(), "agent_settled") })
	frames = h.client.JSON()
	count := 0
	for _, f := range frames {
		if f["type"] == "agent_settled" {
			count++
		}
	}
	if count != 1 || containsType(frames, "session_settled") {
		t.Fatalf("settlements = %d frames = %v", count, typesOf(frames))
	}
	if frames[len(frames)-1]["type"] != "agent_settled" {
		t.Fatalf("last frame = %v", frames[len(frames)-1])
	}
	// Idle abort after a paused cycle settles immediately.
	h.sendClient(t, `{"id":3,"type":"prompt","message":"start sleep 60"}`)
	h.sendChild(t, `{"type":"agent_start"}`)
	h.sendChild(t, `{"type":"agent_end","isTerminal":false}`)
	h.sendChild(t, `{"type":"prompt_result","status":"completed","agentInvoked":true,"sessionSettled":false}`)
	before := 0
	waitUntil(t, "hold prompt processed", func() bool {
		before = 0
		for _, f := range h.client.JSON() {
			if f["type"] == "agent_settled" {
				before++
			}
		}
		return len(h.client.JSON()) > 0 && containsType(h.client.JSON(), "agent_settled")
	})
	h.sendClient(t, `{"type":"abort"}`)
	waitUntil(t, "idle abort settle", func() bool {
		count := 0
		for _, f := range h.client.JSON() {
			if f["type"] == "agent_settled" {
				count++
			}
		}
		return count > before
	})
}
