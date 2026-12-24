package proxy

import "testing"

// T3 and omp frame JSONL on LF only. U+2028/U+2029 inside JSON strings must
// survive both directions instead of splitting a frame.
func TestLfOnlyFramingPreservesUnicodeSeparators(t *testing.T) {
	h := newHarness(t, nil)
	prompt := "{\"type\":\"prompt\",\"message\":\"prefer.\u2028\u2028I want\u2029next\"}"
	h.sendClient(t, prompt)
	waitUntil(t, "prompt forwarded", func() bool { return len(h.childIn.Lines()) == 1 })
	if h.childIn.Lines()[0] != prompt {
		t.Fatalf("prompt rewritten: %q", h.childIn.Lines()[0])
	}

	update := "{\"type\":\"message_update\",\"text_delta\":\"a\u2028b\u2029c\"}"
	h.sendChild(t, update)
	waitUntil(t, "update passed through", func() bool { return len(h.client.Lines()) == 1 })
	if h.client.Lines()[0] != update {
		t.Fatalf("update rewritten: %q", h.client.Lines()[0])
	}
}
