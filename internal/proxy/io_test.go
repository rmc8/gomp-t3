package proxy

import (
	"testing"
	"time"

	"github.com/rmc8/gomp-t3/internal/commands"
)

func TestClientEOFEndsChildStdinOnce(t *testing.T) {
	h := newHarness(t, nil)
	prompt := `{"type":"prompt","message":"hello"}`
	delta := `{"type":"message_update","text_delta":"hi"}`
	h.sendClient(t, prompt)
	h.sendChild(t, delta)
	waitUntil(t, "before EOF", func() bool { return len(h.client.Lines()) >= 1 && len(h.childIn.Lines()) >= 1 })
	if h.childIn.Lines()[0] != prompt || h.client.Lines()[0] != delta {
		t.Fatalf("before EOF child=%v client=%v", h.childIn.Lines(), h.client.Lines())
	}
	if h.childIn.CloseCount() != 0 {
		t.Fatal("closed before EOF")
	}
	if err := h.clientIn.Close(); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "child stdin closed", func() bool { return h.childIn.CloseCount() == 1 })
	// Downstream still flows after client EOF while omp drains.
	postEOF := `{"type":"message_update","text_delta":"bye"}`
	h.sendChild(t, postEOF)
	waitUntil(t, "post-EOF downstream", func() bool { return len(h.client.Lines()) >= 2 })
	if h.client.Lines()[1] != postEOF {
		t.Fatalf("post-EOF frame = %q", h.client.Lines()[1])
	}
	h.pipeline.Stop()
	time.Sleep(20 * time.Millisecond)
	if h.childIn.CloseCount() != 1 {
		t.Fatalf("child stdin closed %d times", h.childIn.CloseCount())
	}
}

func TestPipelineStopCancelsCommandRefresh(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	h := newHarness(t, func(o *Options) {
		o.CommandBridge = commands.NewCommandBridge(t.TempDir(), 20)
	})
	h.sendClient(t, `{"id":9,"type":"get_commands"}`)
	waitUntil(t, "refresh injected", func() bool { return len(h.childIn.Lines()) >= 1 })
	if len(h.client.Lines()) != 0 {
		t.Fatalf("cold answer not deferred: %v", h.client.Lines())
	}
	h.pipeline.Stop()
	time.Sleep(60 * time.Millisecond)
	if len(h.client.Lines()) != 0 {
		t.Fatalf("late answer after stop: %v", h.client.Lines())
	}
}

func TestPassthroughForkAndGetEntries(t *testing.T) {
	h := newHarness(t, nil)
	switchSession := `{"type":"switch_session","sessionPath":"/tmp/s/x.jsonl","id":"r-1"}`
	fork := `{"type":"fork","fromSession":"/tmp/s/x.jsonl","id":"r-2"}`
	h.sendClient(t, switchSession)
	h.sendClient(t, fork)
	waitUntil(t, "both forwarded", func() bool { return len(h.childIn.Lines()) == 2 })
	if h.childIn.Lines()[0] != switchSession || h.childIn.Lines()[1] != fork {
		t.Fatalf("rewritten: %v", h.childIn.Lines())
	}
	getEntries := `{"type":"response","command":"get_entries","success":true,"data":{"entries":[{"id":"e1","type":"text","text":"before compaction"}]}}`
	h.sendChild(t, getEntries)
	waitUntil(t, "get_entries passthrough", func() bool { return len(h.client.Lines()) == 1 })
	if h.client.Lines()[0] != getEntries {
		t.Fatalf("get_entries rewritten: %q", h.client.Lines()[0])
	}
}
