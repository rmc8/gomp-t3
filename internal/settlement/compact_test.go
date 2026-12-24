package settlement

import (
	"strings"
	"testing"
)

func TestManualCompact(t *testing.T) {
	tr := New()
	up := tr.HandleUpstreamFrame(`{"id":"c1","type":"compact","customInstructions":"brief"}`)
	if parse(t, up)["type"] != "compaction_start" || !tr.pendingManualCompact {
		t.Fatalf("start = %q pending=%v", up, tr.pendingManualCompact)
	}
	tr.HandleUpstreamFrame(`{"type":"prompt","message":"hi"}`)
	if !tr.pendingManualCompact {
		t.Fatal("prompt cleared pending compact")
	}
	line := `{"id":"7","type":"response","command":"compact","success":true,"data":{"summary":"Talked about TCP.","tokensBefore":8123}}`
	res := tr.HandleDownstreamFrame(line)
	if !res.Handled {
		t.Fatal("not handled")
	}
	lines := strings.Split(strings.TrimSpace(res.Emit), "\n")
	end := parse(t, lines[0])
	if end["type"] != "compaction_end" || end["aborted"] != false {
		t.Fatalf("end = %v", end)
	}
	result := end["result"].(map[string]any)
	if result["summary"] != "Talked about TCP." || result["tokensBefore"] != float64(8123) {
		t.Fatalf("result = %v", result)
	}
	if parse(t, lines[1])["command"] != "compact" {
		t.Fatalf("forwarded = %q", lines[1])
	}
	if tr.pendingManualCompact {
		t.Fatal("pending not cleared")
	}
}

func TestManualCompactFailureAndWithoutPending(t *testing.T) {
	tr := New()
	tr.HandleUpstreamFrame(`{"type":"compact"}`)
	res := tr.HandleDownstreamFrame(`{"id":"8","type":"response","command":"compact","success":false,"error":"Nothing to compact (session too small)"}`)
	lines := strings.Split(strings.TrimSpace(res.Emit), "\n")
	end := parse(t, lines[0])
	if end["errorMessage"] != "Nothing to compact (session too small)" {
		t.Fatalf("end = %v", end)
	}
	if _, has := end["result"]; has {
		t.Fatalf("failure should not carry result: %v", end)
	}
	if parse(t, lines[1])["success"] != false {
		t.Fatalf("forwarded = %q", lines[1])
	}
	tr2 := New()
	res2 := tr2.HandleDownstreamFrame(`{"id":"9","type":"response","command":"compact","success":true}`)
	if res2.Handled {
		t.Fatalf("without pending handled: %+v", res2)
	}
}

func TestManualCompactionLifecycle(t *testing.T) {
	tr := New()
	if res := tr.HandleDownstreamFrame(`{"type":"manual_compaction_start"}`); !res.Handled || res.Emit != "" {
		t.Fatalf("start = %+v", res)
	}
	if res := tr.HandleDownstreamFrame(`{"type":"manual_compaction_end","aborted":false,"skipped":true,"errorMessage":"Nothing to compact (session too small)"}`); !res.Handled || res.Emit != "" {
		t.Fatalf("end = %+v", res)
	}

	// skipped lifecycle
	tr2 := New()
	tr2.HandleUpstreamFrame(`{"id":"c1","type":"compact"}`)
	tr2.HandleDownstreamFrame(`{"type":"manual_compaction_start"}`)
	tr2.HandleDownstreamFrame(`{"type":"manual_compaction_end","aborted":false,"skipped":true,"errorMessage":"Nothing to compact (session too small)"}`)
	res := tr2.HandleDownstreamFrame(`{"id":"c1","type":"response","command":"compact","success":false,"error":"Nothing to compact (session too small)"}`)
	lines := strings.Split(strings.TrimSpace(res.Emit), "\n")
	if len(lines) != 2 {
		t.Fatalf("lines = %q", res.Emit)
	}
	fwd := parse(t, lines[0])
	if fwd["command"] != "compact" || fwd["success"] != false {
		t.Fatalf("first line must be forwarded response: %v", fwd)
	}
	end := parse(t, lines[1])
	if end["type"] != "compaction_end" || end["aborted"] != false {
		t.Fatalf("end = %v", end)
	}
	if end["result"].(map[string]any)["summary"] != "Nothing to compact (session too small)" {
		t.Fatalf("summary = %v", end["result"])
	}
	if _, has := end["errorMessage"]; has {
		t.Fatalf("skipped must not fail: %v", end)
	}
	if tr2.pendingManualCompact {
		t.Fatal("pending not cleared")
	}

	// success response with remembered error uses remembered error as summary
	tr3 := New()
	tr3.HandleUpstreamFrame(`{"type":"compact"}`)
	tr3.HandleDownstreamFrame(`{"type":"manual_compaction_start"}`)
	tr3.HandleDownstreamFrame(`{"type":"manual_compaction_end","aborted":false,"skipped":true,"errorMessage":"Nothing to compact (session too small)"}`)
	res3 := tr3.HandleDownstreamFrame(`{"id":"c2","type":"response","command":"compact","success":true,"data":{"summary":"Talked about TCP."}}`)
	lines3 := strings.Split(strings.TrimSpace(res3.Emit), "\n")
	end3 := parse(t, lines3[1])
	if end3["result"].(map[string]any)["summary"] != "Nothing to compact (session too small)" {
		t.Fatalf("fallback summary = %v", end3)
	}

	// aborted closes before response
	tr4 := New()
	tr4.HandleUpstreamFrame(`{"type":"compact"}`)
	tr4.HandleDownstreamFrame(`{"type":"manual_compaction_start"}`)
	tr4.HandleDownstreamFrame(`{"type":"manual_compaction_end","aborted":true,"skipped":false}`)
	res4 := tr4.HandleDownstreamFrame(`{"id":"c3","type":"response","command":"compact","success":false,"error":"Compaction aborted"}`)
	lines4 := strings.Split(strings.TrimSpace(res4.Emit), "\n")
	end4 := parse(t, lines4[0])
	if end4["aborted"] != true || end4["willRetry"] != false {
		t.Fatalf("aborted end = %v", end4)
	}
	if parse(t, lines4[1])["id"] != "c3" {
		t.Fatalf("response order wrong: %q", res4.Emit)
	}

	// non-skipped non-aborted keeps legacy order (end before response)
	tr5 := New()
	tr5.HandleUpstreamFrame(`{"type":"compact"}`)
	tr5.HandleDownstreamFrame(`{"type":"manual_compaction_start"}`)
	tr5.HandleDownstreamFrame(`{"type":"manual_compaction_end","aborted":false,"skipped":false}`)
	res5 := tr5.HandleDownstreamFrame(`{"id":"8","type":"response","command":"compact","success":false,"error":"omp context compaction failed."}`)
	lines5 := strings.Split(strings.TrimSpace(res5.Emit), "\n")
	if parse(t, lines5[0])["errorMessage"] != "omp context compaction failed." || parse(t, lines5[1])["success"] != false {
		t.Fatalf("legacy order = %q", res5.Emit)
	}

	// lifecycle outcome must not leak into next compact
	tr6 := New()
	tr6.HandleUpstreamFrame(`{"type":"compact"}`)
	tr6.HandleDownstreamFrame(`{"type":"manual_compaction_start"}`)
	tr6.HandleDownstreamFrame(`{"type":"manual_compaction_end","aborted":false,"skipped":true,"errorMessage":"Nothing to compact (session too small)"}`)
	tr6.HandleDownstreamFrame(`{"id":"c1","type":"response","command":"compact","success":false,"error":"Nothing to compact (session too small)"}`)
	tr6.HandleUpstreamFrame(`{"type":"compact"}`)
	res6 := tr6.HandleDownstreamFrame(`{"id":"c2","type":"response","command":"compact","success":false,"error":"Nothing to compact (session too small)"}`)
	lines6 := strings.Split(strings.TrimSpace(res6.Emit), "\n")
	end6 := parse(t, lines6[0])
	if end6["errorMessage"] != "Nothing to compact (session too small)" {
		t.Fatalf("leaked skip state: %v", end6)
	}
	if _, has := end6["result"]; has {
		t.Fatal("unexpected result on legacy failure")
	}
	if parse(t, lines6[1])["type"] != "response" {
		t.Fatalf("legacy emitted = %q", res6.Emit)
	}

	// non-frame quoting line passes through
	tr7 := New()
	tr7.HandleUpstreamFrame(`{"type":"compact"}`)
	if res := tr7.HandleDownstreamFrame(`log line mentioning "manual_compaction_end"`); res.Handled {
		t.Fatalf("quoting line handled: %+v", res)
	}
}

func TestLocalCommandSettle(t *testing.T) {
	for _, response := range []string{
		`{"id":9,"type":"response","command":"prompt","success":true,"data":{"agentInvoked":false}}`,
		`{"id":9,"type":"response","command":"prompt","success":true,"data":{"agentInvoked": false}}`,
	} {
		tr := New()
		res := tr.HandleDownstreamFrame(response)
		if !res.Handled || res.Suppress {
			t.Fatalf("res = %+v", res)
		}
		lines := strings.Split(strings.TrimSpace(res.Emit), "\n")
		if len(lines) != 2 {
			t.Fatalf("lines = %q", res.Emit)
		}
		if parse(t, lines[0])["type"] != "response" {
			t.Fatalf("first line = %q", lines[0])
		}
		settled := parse(t, lines[1])
		if settled["type"] != "agent_settled" || settled["aborted"] != false {
			t.Fatalf("settled = %v", settled)
		}
	}
	tr := New()
	if res := tr.HandleDownstreamFrame(`{"id":10,"type":"response","command":"prompt","success":true,"data":{"agentInvoked":true}}`); res.Handled {
		t.Fatalf("agent invoked response handled: %+v", res)
	}
	if res := tr.HandleDownstreamFrame(`{"id":11,"type":"response","command":"get_state","success":true,"data":{"agentInvoked":false}}`); res.Handled {
		t.Fatalf("other command handled: %+v", res)
	}
}
