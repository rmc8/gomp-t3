package settlement

import (
	"encoding/json"
	"testing"
)

func TestResultlessInPlaceCompactionSucceeds(t *testing.T) {
	for _, action := range []string{"shake", "spotlight"} {
		t.Run(action, func(t *testing.T) {
			tr := New()
			tr.HandleDownstreamFrame(`{"type":"auto_compaction_start","reason":"idle","action":"` + action + `"}`)
			res := tr.HandleDownstreamFrame(`{"type":"auto_compaction_end","action":"` + action + `","aborted":false,"willRetry":false,"skipped":false}`)
			if !res.Handled {
				t.Fatal("end not handled")
			}
			lines := splitLines(res.Emit)
			if len(lines) != 2 {
				t.Fatalf("expected start+end lines, got %q", res.Emit)
			}
			if got := parseJSON(t, lines[0])["type"]; got != "compaction_start" {
				t.Fatalf("first type = %v", got)
			}
			end := parseJSON(t, lines[1])
			if end["type"] != "compaction_end" || end["aborted"] != false {
				t.Fatalf("end = %v", end)
			}
			result, ok := end["result"].(map[string]any)
			if !ok || result["summary"] != "Context compacted." {
				t.Fatalf("synthesized result = %v", end["result"])
			}

			// Failures keep their error and never gain a fabricated result.
			failed := tr.HandleDownstreamFrame(`{"type":"auto_compaction_end","action":"` + action + `","aborted":false,"willRetry":false,"skipped":false,"errorMessage":"failed"}`)
			failedEnd := parseJSON(t, splitLines(failed.Emit)[0])
			if _, has := failedEnd["result"]; has {
				t.Fatalf("failed end gained result: %v", failedEnd)
			}
			if failedEnd["errorMessage"] != "failed" {
				t.Fatalf("failed end = %v", failedEnd)
			}
		})
	}

	// Aborted and skipped attempts are not rewritten into success results.
	tr := New()
	aborted := tr.HandleDownstreamFrame(`{"type":"auto_compaction_end","action":"shake","aborted":true,"willRetry":false,"skipped":false}`)
	abortedEnd := parseJSON(t, splitLines(aborted.Emit)[0])
	if abortedEnd["aborted"] != true {
		t.Fatalf("aborted flag lost: %v", abortedEnd)
	}
	if _, has := abortedEnd["result"]; has {
		t.Fatalf("aborted end gained result: %v", abortedEnd)
	}
	tr2 := New()
	skipped := tr2.HandleDownstreamFrame(`{"type":"auto_compaction_end","action":"shake","aborted":false,"willRetry":false,"skipped":true}`)
	if !skipped.Handled || !skipped.Suppress || skipped.Emit != "" {
		t.Fatalf("skipped pair = %+v", skipped)
	}
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			if i > start {
				out = append(out, s[start:i])
			}
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

func parseJSON(t *testing.T, line string) map[string]any {
	t.Helper()
	var parsed map[string]any
	if err := json.Unmarshal([]byte(line), &parsed); err != nil {
		t.Fatalf("parse %q: %v", line, err)
	}
	return parsed
}
