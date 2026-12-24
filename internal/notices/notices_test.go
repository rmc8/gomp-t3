package notices

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNotifyFrameShape(t *testing.T) {
	raw := NotifyFrame(1, "Run held open: pending background work")
	if !strings.HasSuffix(raw, "\n") || strings.Count(raw, "\n") != 1 {
		t.Fatal("must be one JSON line")
	}
	var frame map[string]any
	if err := json.Unmarshal([]byte(raw), &frame); err != nil {
		t.Fatal(err)
	}
	if frame["type"] != "extension_ui_request" || frame["method"] != "notify" ||
		frame["notifyType"] != "info" || frame["id"] != "ompt3-notice-1" {
		t.Fatalf("unexpected frame: %v", frame)
	}
	if s, _ := frame["message"].(string); s == "" {
		t.Fatal("empty message")
	}
}

func TestHoldOpenText(t *testing.T) {
	cases := []struct {
		info *HoldOpenInfo
		want string
	}{
		{&HoldOpenInfo{1, true}, "Run held open: 1 pending subagent"},
		{&HoldOpenInfo{3, true}, "Run held open: 3 pending subagents"},
		{&HoldOpenInfo{0, false}, "Run held open: pending background work"},
		{&HoldOpenInfo{5, false}, "Run held open: pending background work"},
		{&HoldOpenInfo{}, "Run held open: pending background work"},
		{nil, "Run held open: pending background work"},
	}
	for _, c := range cases {
		if got := HoldOpenText(c.info); got != c.want {
			t.Errorf("HoldOpenText(%+v)=%q want %q", c.info, got, c.want)
		}
	}
}

func TestHoldOpenTrackerDedupesBySignature(t *testing.T) {
	var lines []string
	tracker := NewHoldOpenTracker(func(line string) { lines = append(lines, line) })
	if !tracker.Tick(&HoldOpenInfo{0, false}) {
		t.Fatal("first tick should emit")
	}
	if tracker.Tick(&HoldOpenInfo{0, false}) {
		t.Fatal("same signature should not emit")
	}
	if tracker.Tick(&HoldOpenInfo{2, true}) == false {
		t.Fatal("new signature should emit")
	}
	if tracker.Tick(&HoldOpenInfo{2, true}) {
		t.Fatal("same count should not emit")
	}
	if !tracker.Tick(&HoldOpenInfo{1, true}) {
		t.Fatal("changed count should emit")
	}
	if len(lines) != 3 {
		t.Fatalf("emitted %d lines", len(lines))
	}
	var frame map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &frame); err != nil {
		t.Fatal(err)
	}
	if frame["message"] != "Run held open: 2 pending subagents" {
		t.Fatalf("message = %v", frame["message"])
	}
	tracker.Clear()
	if !tracker.Tick(&HoldOpenInfo{1, true}) {
		t.Fatal("fresh interval should emit")
	}
	for _, line := range lines {
		if strings.Contains(line, "agent_settled") || strings.Contains(line, "session_settled") {
			t.Fatal("hold notice carries settle vocabulary")
		}
	}
}
