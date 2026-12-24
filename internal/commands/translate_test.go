package commands

import "testing"

func TestTranslateProjectsSources(t *testing.T) {
	b := NewCommandBridge(t.TempDir(), 0)
	out := b.Translate(catalogMaps(t))
	want := []map[string]any{
		{"name": "context", "description": "Show context usage", "source": "extension"},
		{"name": "stats", "description": "Launch the local stats dashboard", "source": "extension"},
		{"name": "skill:commit", "description": "Commit staged changes", "source": "skill"},
		{"name": "review", "description": "Launch interactive code review", "source": "prompt"},
		{"name": "init", "description": "Generate AGENTS.md", "source": "prompt"},
		{"name": "autoresearch", "description": "Toggle builtin autoresearch mode", "source": "extension"},
		{"name": "future-kind", "description": "Unknown source", "source": "extension"},
		{"name": "nodesc", "description": "", "source": "extension"},
	}
	if len(out) != len(want) {
		t.Fatalf("len %d want %d", len(out), len(want))
	}
	for i := range want {
		if mustJSON(t, out[i]) != mustJSON(t, want[i]) {
			t.Errorf("entry %d = %v want %v", i, out[i], want[i])
		}
	}
	if out := b.Translate(nil); out == nil || len(out) != 0 {
		t.Fatalf("nil catalog = %#v", out)
	}
}

func TestPushCacheAndQuoting(t *testing.T) {
	b := NewCommandBridge(t.TempDir(), 0)
	res := b.HandleDownstreamFrame(`{"type":"available_commands_update","commands":` + catalogJSON + `}`)
	if !res.Handled || res.Emit != "" {
		t.Fatalf("push = %+v", res)
	}
	if len(b.Commands()) != 8 {
		t.Fatalf("cached %d", len(b.Commands()))
	}
	quoting := `{"type":"message_update","assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"omp pushes {\"type\":\"available_commands_update\"} at startup"}}`
	if res := b.HandleDownstreamFrame(quoting); res.Handled {
		t.Fatal("quoted literal must pass through")
	}
	if res := b.HandleDownstreamFrame(`not json with "available_commands_update" inside`); res.Handled {
		t.Fatal("malformed push must pass through")
	}
}
