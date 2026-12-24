package proxy

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGetCommandsWarmColdAndLocalOutput(t *testing.T) {
	h := newHarness(t, nil)
	// Catalog push cached and suppressed.
	h.sendChild(t, `{"type":"available_commands_update","commands":[{"name":"context","description":"Show context usage","source":"builtin"},{"name":"skill:commit","description":"Commit staged changes","source":"skill"}]}`)
	// Wait until consumed: send another frame after and ensure no client output from push.
	h.sendChild(t, `{"type":"message_update","text_delta":"probe"}`)
	waitUntil(t, "probe passthrough", func() bool { return len(h.client.Lines()) >= 1 })
	if len(h.client.Lines()) != 1 {
		t.Fatalf("catalog push leaked: %v", h.client.Lines())
	}
	h.sendClient(t, `{"id":"probe-1","type":"get_commands"}`)
	waitUntil(t, "get_commands answer", func() bool { return len(h.client.Lines()) >= 2 })
	var resp map[string]any
	_ = json.Unmarshal([]byte(h.client.Lines()[1]), &resp)
	if resp["id"] != "probe-1" || resp["command"] != "get_commands" || resp["success"] != true {
		t.Fatalf("resp = %v", resp)
	}
	cmds := resp["data"].(map[string]any)["commands"].([]any)
	if len(cmds) != 2 || cmds[0].(map[string]any)["source"] != "extension" || cmds[1].(map[string]any)["source"] != "skill" {
		t.Fatalf("cmds = %v", cmds)
	}
	if len(h.childIn.Lines()) != 0 {
		t.Fatalf("warm cache touched omp: %v", h.childIn.Lines())
	}

	// Cold cache injects one refresh and defers the answer.
	h2 := newHarness(t, nil)
	h2.sendClient(t, `{"id":5,"type":"get_commands"}`)
	waitUntil(t, "refresh injected", func() bool { return len(h2.childIn.Lines()) >= 1 })
	if len(h2.client.Lines()) != 0 {
		t.Fatalf("cold answer not deferred: %v", h2.client.Lines())
	}
	var injected map[string]any
	_ = json.Unmarshal([]byte(h2.childIn.Lines()[0]), &injected)
	if injected["type"] != "get_available_commands" || !strings.HasPrefix(injected["id"].(string), "ompt3-cmds-") {
		t.Fatalf("injected = %v", injected)
	}
	h2.sendChild(t, `{"id":"`+injected["id"].(string)+`","type":"response","success":true,"data":{"commands":[{"name":"stats","description":"Stats dashboard","source":"builtin"}]}}`)
	waitUntil(t, "cold answer", func() bool { return len(h2.client.Lines()) >= 1 })
	var cold map[string]any
	_ = json.Unmarshal([]byte(h2.client.Lines()[0]), &cold)
	if cold["id"] != float64(5) {
		t.Fatalf("cold answer = %v", cold)
	}
	data := cold["data"].(map[string]any)["commands"].([]any)
	if len(data) != 1 || data[0].(map[string]any)["source"] != "extension" {
		t.Fatalf("cold commands = %v", data)
	}
	if len(h2.childIn.Lines()) != 1 {
		t.Fatalf("refresh response leaked: %v", h2.childIn.Lines())
	}

	// Local slash command output renders and turn settles.
	h3 := newHarness(t, nil)
	h3.sendClient(t, `{"id":77,"type":"prompt","message":"/context"}`)
	h3.sendChild(t, `{"type":"command_output","text":"\u001b[32mContext window:\u001b[39m 1% used"}`)
	h3.sendChild(t, `{"id":77,"type":"response","command":"prompt","success":true,"data":{"agentInvoked":false}}`)
	waitUntil(t, "local command settled", func() bool { return containsType(h3.client.JSON(), "agent_settled") })
	frames := h3.client.JSON()
	var rendered map[string]any
	for _, f := range frames {
		if f["type"] == "message_update" {
			rendered = f
		}
	}
	if rendered == nil {
		t.Fatalf("no rendered output in %v", typesOf(frames))
	}
	ev := rendered["assistantMessageEvent"].(map[string]any)
	if ev["type"] != "text_end" {
		t.Fatalf("event = %v", ev)
	}
	content, _ := ev["content"].(string)
	if !strings.HasPrefix(content, "```") || !strings.Contains(content, "Context window: 1% used") {
		t.Fatalf("content = %q", content)
	}
	if frames[len(frames)-1]["type"] != "agent_settled" || frames[len(frames)-1]["aborted"] != false {
		t.Fatalf("last = %v", frames[len(frames)-1])
	}
}
