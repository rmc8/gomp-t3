package commands

import (
	"encoding/json"
	"testing"
)

const catalogJSON = `[
	{"name":"context","description":"Show context usage","source":"builtin"},
	{"name":"stats","description":"Launch the local stats dashboard","source":"builtin"},
	{"name":"skill:commit","description":"Commit staged changes","source":"skill"},
	{"name":"review","description":"Launch interactive code review","source":"custom"},
	{"name":"init","description":"Generate AGENTS.md","source":"file"},
	{"name":"autoresearch","description":"Toggle builtin autoresearch mode","source":"extension"},
	{"name":"future-kind","description":"Unknown source","source":"hologram"},
	{"name":"nodesc","source":"builtin"}
]`

func catalogMaps(t *testing.T) []map[string]any {
	t.Helper()
	var arr []any
	if err := json.Unmarshal([]byte(catalogJSON), &arr); err != nil {
		t.Fatal(err)
	}
	out := make([]map[string]any, 0, len(arr))
	for _, item := range arr {
		out = append(out, item.(map[string]any))
	}
	return out
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
