package commands

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCommandOutputRendering(t *testing.T) {
	b := NewCommandBridge(t.TempDir(), 0)
	raw := `{"type":"command_output","text":"\u001b[38;5;60mContext window:\u001b[39m 1000000 tokens (1% used)\n  System prompt  [\u001b[38;5;60m░░░░\u001b[39m] 1% 6748 tokens\n  Messages      [░░] 10% 100933 tokens"}`
	res := b.HandleDownstreamFrame(raw)
	if !res.Handled {
		t.Fatal("not handled")
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(res.Emit)), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["type"] != "message_update" {
		t.Fatalf("type = %v", parsed["type"])
	}
	ev := parsed["assistantMessageEvent"].(map[string]any)
	want := "```\nContext window: 1000000 tokens (1% used)\n  System prompt  [░░░░] 1% 6748 tokens\n  Messages      [░░] 10% 100933 tokens\n```"
	if ev["type"] != "text_end" || ev["content"] != want || ev["contentIndex"] != float64(0) {
		t.Fatalf("event = %#v", ev)
	}
	if got := ToMarkdownBlock("uses `inline` code"); got != "```\nuses `inline` code\n```" {
		t.Fatalf("block = %q", got)
	}
	if got := ToMarkdownBlock("```\nfence\n```"); got != "````\n```\nfence\n```\n````" {
		t.Fatalf("fence block = %q", got)
	}
	blank := b.HandleDownstreamFrame(`{"type":"command_output","text":"\u001b[0m\n\n"}`)
	if !blank.Handled || blank.Emit != "" {
		t.Fatalf("blank = %+v", blank)
	}
	malformed := b.HandleDownstreamFrame(`not json with "command_output" inside`)
	if malformed.Handled {
		t.Fatal("malformed passed")
	}
	other := b.HandleDownstreamFrame(`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"hi"}}`)
	if other.Handled {
		t.Fatal("ordinary frame handled")
	}
}
