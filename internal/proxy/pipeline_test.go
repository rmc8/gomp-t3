package proxy

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFullTurnLifecycle(t *testing.T) {
	h := newHarness(t, nil)
	h.sendClient(t, `{"type": "get_available_models", "id": "req-init"}`)
	waitUntil(t, "model response", func() bool { return len(h.client.Lines()) >= 1 })
	if len(h.childIn.Lines()) != 0 {
		t.Fatalf("get_available_models forwarded to child: %v", h.childIn.Lines())
	}
	var modelResp map[string]any
	_ = json.Unmarshal([]byte(h.client.Lines()[0]), &modelResp)
	if modelResp["id"] != "req-init" || modelResp["command"] != "get_available_models" || modelResp["success"] != true {
		t.Fatalf("modelResp = %v", modelResp)
	}
	models := modelResp["models"].([]any)
	if len(models) == 0 {
		t.Fatal("empty models")
	}

	prompt := `{"type": "prompt", "message": "Write a hello world function"}`
	h.sendClient(t, prompt)
	waitUntil(t, "prompt forwarded", func() bool { return len(h.childIn.Lines()) == 1 })
	if h.childIn.Lines()[0] != prompt {
		t.Fatalf("prompt = %q", h.childIn.Lines()[0])
	}

	h.sendChild(t, `{"type": "turn_start", "turn": 1}`)
	h.sendChild(t, `{"type": "message_update", "thinking_delta": "Planning code..."}`)
	h.sendChild(t, `{"type": "message_update", "text_delta": "function hello() { return \"hello\"; }"}`)
	h.sendChild(t, `{"type": "turn_end", "turn": 1, "usage": {"input": 100, "output": 25}}`)
	h.sendChild(t, `{"type": "prompt_result", "status": "completed"}`)
	h.sendChild(t, `{"type": "session_settled"}`)
	waitUntil(t, "agent_settled", func() bool { return containsType(h.client.JSON(), "agent_settled") })

	types := typesOf(h.client.JSON())
	for _, want := range []string{"turn_start", "message_update", "turn_end", "agent_settled"} {
		found := false
		for _, typ := range types {
			if typ == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing %s in %v", want, types)
		}
	}
	for _, unwanted := range []string{"prompt_result", "session_settled"} {
		for _, typ := range types {
			if typ == unwanted {
				t.Fatalf("%s leaked to client: %v", unwanted, types)
			}
		}
	}
	for _, f := range h.client.JSON() {
		if f["type"] == "agent_settled" && f["aborted"] != false {
			t.Fatalf("agent_settled aborted = %v", f["aborted"])
		}
	}
}

func TestAbortedTurnAndPayloadPassthrough(t *testing.T) {
	h := newHarness(t, nil)
	approval := `{"type":"extension_ui_request","id":"dlg-1","method":"confirm","params":{"message":"Allow bash?"}}`
	h.sendChild(t, approval)
	waitUntil(t, "approval passthrough", func() bool { return len(h.client.Lines()) == 1 })
	if h.client.Lines()[0] != approval {
		t.Fatalf("approval rewritten: %q", h.client.Lines()[0])
	}
	response := `{"type":"extension_ui_response","id":"dlg-1","response":{"confirmed":true}}`
	h.sendClient(t, response)
	waitUntil(t, "approval response", func() bool { return len(h.childIn.Lines()) == 1 })
	if h.childIn.Lines()[0] != response {
		t.Fatalf("response rewritten: %q", h.childIn.Lines()[0])
	}
	usage := `{"type":"turn_end","turn":1,"usage":{"input":7348,"output":42,"cost":{"total":0.000725}}}`
	h.sendChild(t, usage)
	waitUntil(t, "usage passthrough", func() bool { return len(h.client.Lines()) == 2 })
	if h.client.Lines()[1] != usage {
		t.Fatalf("usage rewritten: %q", h.client.Lines()[1])
	}

	h.sendClient(t, `{"type": "prompt", "message": "Long generation"}`)
	h.sendClient(t, `{"type": "abort"}`)
	h.sendChild(t, `{"type": "prompt_result", "status": "aborted"}`)
	h.sendChild(t, `{"type": "session_settled"}`)
	waitUntil(t, "aborted settle", func() bool {
		for _, f := range h.client.JSON() {
			if f["type"] == "agent_settled" && f["aborted"] == true {
				return true
			}
		}
		return false
	})
}

func TestSetModelPrefixNormalization(t *testing.T) {
	h := newHarness(t, nil)
	h.sendClient(t, `{"type": "set_model", "provider": "openrouter", "modelId": "openrouter/deepseek/deepseek-v4.1-flash"}`)
	waitUntil(t, "set_model forwarded", func() bool { return len(h.childIn.Lines()) == 1 })
	var fwd map[string]any
	_ = json.Unmarshal([]byte(h.childIn.Lines()[0]), &fwd)
	if fwd["type"] != "set_model" || fwd["provider"] != "openrouter" || fwd["modelId"] != "deepseek/deepseek-v4.1-flash" {
		t.Fatalf("fwd = %v", fwd)
	}
	h.sendClient(t, `{"type": "set_model", "provider": "openrouter", "modelId": "deepseek/deepseek-v4.1-flash"}`)
	waitUntil(t, "second set_model", func() bool { return len(h.childIn.Lines()) == 2 })
	if h.childIn.Lines()[1] != `{"type": "set_model", "provider": "openrouter", "modelId": "deepseek/deepseek-v4.1-flash"}` {
		t.Fatalf("clean model rewritten: %q", h.childIn.Lines()[1])
	}
}

func TestReadyTriggersSubscription(t *testing.T) {
	h := newHarness(t, nil)
	h.sendChild(t, `{"type":"ready","version":"18.11.3"}`)
	waitUntil(t, "subscription", func() bool {
		for _, f := range h.childIn.JSON() {
			if f["type"] == "set_subagent_subscription" && f["level"] == "events" {
				return true
			}
		}
		return false
	})
}

func TestManualCompactSynthesis(t *testing.T) {
	h := newHarness(t, nil)
	h.sendClient(t, `{"id":"c1","type":"compact","customInstructions":"Keep it brief."}`)
	waitUntil(t, "compaction_start", func() bool { return len(h.client.Lines()) >= 1 && len(h.childIn.Lines()) >= 1 })
	if !strings.Contains(h.childIn.Lines()[0], `"type":"compact"`) {
		t.Fatalf("compact not forwarded: %q", h.childIn.Lines()[0])
	}
	start := h.client.JSON()[0]
	if start["type"] != "compaction_start" {
		t.Fatalf("start = %v", start)
	}
	h.sendChild(t, `{"id":"c1","type":"response","command":"compact","success":true,"data":{"summary":"Compacted the session.","tokensBefore":4200}}`)
	waitUntil(t, "compaction end", func() bool { return len(h.client.Lines()) >= 3 })
	frames := h.client.JSON()
	end := frames[1]
	if end["type"] != "compaction_end" {
		t.Fatalf("end = %v", end)
	}
	result := end["result"].(map[string]any)
	if result["summary"] != "Compacted the session." || result["tokensBefore"] != float64(4200) {
		t.Fatalf("result = %v", result)
	}
	if frames[2]["command"] != "compact" || frames[2]["success"] != true {
		t.Fatalf("forwarded response = %v", frames[2])
	}
}
