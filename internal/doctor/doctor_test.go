package doctor

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func withTempStateHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	t.Setenv("OMPT3_ISSUES", "0")
	return dir
}

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	done := make(chan string)
	go func() {
		data, _ := io.ReadAll(r)
		done <- string(data)
	}()
	fn()
	_ = w.Close()
	os.Stderr = old
	return <-done
}

func TestNoteSettledRecordsLastGood(t *testing.T) {
	withTempStateHome(t)
	d := New(DoctorOptions{OmpVersion: "18.11.3", ShimVersion: "0.1.0"})
	d.NoteSettled()
	data, err := os.ReadFile(StatePath())
	if err != nil {
		t.Fatal(err)
	}
	var state map[string]any
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	lastGood := state["lastGood"].(map[string]any)
	if lastGood["ompVersion"] != "18.11.3" || lastGood["shimVersion"] != "0.1.0" {
		t.Fatalf("lastGood = %v", lastGood)
	}
	// Second identical settle must not rewrite the file.
	st1, _ := os.Stat(StatePath())
	time.Sleep(15 * time.Millisecond)
	d.NoteSettled()
	st2, _ := os.Stat(StatePath())
	if !st1.ModTime().Equal(st2.ModTime()) {
		t.Fatal("identical settle rewrote state")
	}
}

func TestFailedProbeRunsOnce(t *testing.T) {
	withTempStateHome(t)
	calls := 0
	d := New(DoctorOptions{
		ExecFile: func(path string, args []string, timeout time.Duration) (string, error) {
			calls++
			return "", errors.New("probe died")
		},
	})
	d.Init("omp", "", "0.1.0")
	d.NoteSettled()
	d.NoteSettled()
	if calls != 1 {
		t.Fatalf("probe calls = %d", calls)
	}
	if d.CurrentOmpVersion() != "" {
		t.Fatalf("version = %q", d.CurrentOmpVersion())
	}
	if d.StateSnapshot().LastGood != nil {
		t.Fatalf("lastGood recorded despite no version")
	}
}

func TestSuccessfulProbeParsesVersion(t *testing.T) {
	withTempStateHome(t)
	d := New(DoctorOptions{
		ExecFile: func(path string, args []string, timeout time.Duration) (string, error) {
			return "omp 19.4.9\n", nil
		},
	})
	d.Init("/fake/omp", "", "0.1.0")
	if got := d.CurrentOmpVersion(); got != "19.4.9" {
		t.Fatalf("version = %q", got)
	}
	d.NoteSettled()
	if d.StateSnapshot().LastGood.OmpVersion != "19.4.9" {
		t.Fatalf("state = %+v", d.StateSnapshot().LastGood)
	}
}

func TestIssuesDisabledStillPrintsBanner(t *testing.T) {
	withTempStateHome(t)
	t.Setenv("OMPT3_ISSUES", "0")
	d := New(DoctorOptions{OmpVersion: "18.12.0"})
	filed := 0
	d.FileIssue = func(Drift, *LastGood, string) { filed++ }
	out := captureStderr(t, func() {
		d.Report(Drift{Signature: "settle-missing:18.12.0", Side: "omp", Title: "T", Detail: "D", Sample: map[string]any{}}, ReportOptions{})
	})
	if !strings.Contains(out, "contract changed") {
		t.Fatalf("banner missing: %q", out)
	}
	if filed != 0 {
		t.Fatalf("filed = %d", filed)
	}
}

func TestWatchdogSynthesisAndCancel(t *testing.T) {
	withTempStateHome(t)
	d := New(DoctorOptions{OmpVersion: "18.11.3", Watchdog: 20 * time.Millisecond})
	synthCh := make(chan string, 1)
	d.OnSynth = func(line string) { synthCh <- line }
	d.ObserveDownstream(`{"type":"prompt_result","agentInvoked":true,"sessionSettled":true,"status":"completed"}`)
	select {
	case line := <-synthCh:
		t.Fatalf("fired too early: %q", line)
	case <-time.After(5 * time.Millisecond):
	}
	select {
	case line := <-synthCh:
		var parsed map[string]any
		_ = json.Unmarshal([]byte(line), &parsed)
		if parsed["type"] != "agent_settled" || parsed["aborted"] != false {
			t.Fatalf("synth = %s", line)
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("watchdog did not fire")
	}
	d.Stop()

	d2 := New(DoctorOptions{OmpVersion: "18.11.3", Watchdog: 20 * time.Millisecond})
	var synth string
	d2.OnSynth = func(line string) { synth = line }
	d2.ObserveDownstream(`{"type":"prompt_result","agentInvoked":true,"sessionSettled":true,"status":"completed"}`)
	d2.ObserveDownstream(`{"type":"session_settled"}`)
	time.Sleep(60 * time.Millisecond)
	if synth != "" {
		t.Fatalf("cancelled watchdog fired: %q", synth)
	}
	d2.Stop()
}

func TestReportDriftAndRateLimit(t *testing.T) {
	withTempStateHome(t)
	d := New(DoctorOptions{OmpVersion: "18.12.0"})
	d.StateSnapshot().LastGood = &LastGood{OmpVersion: "18.11.3", ShimVersion: ptr("0.1.0"), At: time.Now().UnixMilli()}
	out := captureStderr(t, func() {
		drift := Drift{Signature: "settle-missing:18.12.0", Side: "omp", Title: "T", Detail: "D", Sample: map[string]any{}}
		d.Report(drift, ReportOptions{})
		d.Report(drift, ReportOptions{})
	})
	if !strings.Contains(out, "contract changed") {
		t.Fatal("missing banner")
	}
	if !strings.Contains(out, "18.11.3") {
		t.Fatal("missing last good version")
	}
	if !strings.Contains(strings.ToLower(out), "roll back") {
		t.Fatal("missing rollback guidance")
	}
	if !strings.Contains(out, "rmc8/gomp-t3") {
		t.Fatal("missing issue tracker reference")
	}
	if _, ok := d.StateSnapshot().IssuesFiled["settle-missing:18.12.0"]; !ok {
		t.Fatal("rate-limit ledger missing signature")
	}
}

func TestWatchdogNoticeBeforeSettle(t *testing.T) {
	withTempStateHome(t)
	d := New(DoctorOptions{OmpVersion: "18.11.3", Watchdog: 20 * time.Millisecond})
	type event struct{ kind, line string }
	events := make(chan event, 2)
	d.OnNotice = func(line string) { events <- event{"notice", line} }
	d.OnSynth = func(line string) { events <- event{"settle", line} }
	d.ObserveDownstream(`{"type":"prompt_result","agentInvoked":true,"sessionSettled":true,"status":"completed"}`)
	var out []event
	deadline := time.After(time.Second)
	for len(out) < 2 {
		select {
		case ev := <-events:
			out = append(out, ev)
		case <-deadline:
			d.Stop()
			t.Fatalf("timed out waiting for events: %+v", out)
		}
	}
	d.Stop()
	if out[0].kind != "notice" || out[1].kind != "settle" {
		t.Fatalf("out = %+v", out)
	}
	var frame map[string]any
	_ = json.Unmarshal([]byte(out[0].line), &frame)
	if frame["type"] != "extension_ui_request" || frame["method"] != "notify" ||
		!strings.Contains(frame["message"].(string), "session_settled") {
		t.Fatalf("notice frame = %v", frame)
	}
	var settle map[string]any
	_ = json.Unmarshal([]byte(out[1].line), &settle)
	if settle["type"] != "agent_settled" {
		t.Fatalf("settle = %v", settle)
	}
}

func TestDriftNoticeSharesRateLimit(t *testing.T) {
	withTempStateHome(t)
	d := New(DoctorOptions{OmpVersion: "18.12.0"})
	var notices []map[string]any
	d.OnNotice = func(line string) {
		var frame map[string]any
		_ = json.Unmarshal([]byte(line), &frame)
		notices = append(notices, frame)
	}
	drift := Drift{Signature: "settle-missing:18.12.0", Side: "omp", Title: "session_settled vanished", Detail: "D", Sample: map[string]any{}}
	out := captureStderr(t, func() {
		d.Report(drift, ReportOptions{Notify: true})
		if len(notices) != 1 || notices[0]["method"] != "notify" || notices[0]["notifyType"] != "info" ||
			!strings.Contains(notices[0]["message"].(string), "session_settled vanished") {
			t.Errorf("notices = %v", notices)
		}
		d.Report(drift, ReportOptions{Notify: true})
	})
	if len(notices) != 1 {
		t.Fatalf("second report emitted notice: %v", notices)
	}
	if strings.Count(out, "contract changed") != 2 {
		t.Fatalf("banner count in %q", out)
	}
}

func TestReportFilesIssueWhenEnabled(t *testing.T) {
	withTempStateHome(t)
	t.Setenv("OMPT3_ISSUES", "1")
	d := New(DoctorOptions{OmpVersion: "18.12.0"})
	filed := make(chan Drift, 1)
	d.FileIssue = func(drift Drift, _ *LastGood, _ string) { filed <- drift }
	drift := Drift{Signature: "settle-missing:18.12.0", Side: "omp", Title: "T", Detail: "D", Sample: map[string]any{}}
	captureStderr(t, func() { d.Report(drift, ReportOptions{}) })
	select {
	case got := <-filed:
		if got.Signature != drift.Signature {
			t.Fatalf("filed signature = %q", got.Signature)
		}
	case <-time.After(time.Second):
		t.Fatal("enabled reporter did not invoke FileIssue")
	}
}

func TestDiscoveryFailureNoNotice(t *testing.T) {
	withTempStateHome(t)
	d := New(DoctorOptions{OmpVersion: "18.12.0"})
	notices := 0
	d.OnNotice = func(string) { notices++ }
	captureStderr(t, func() { d.ReportDiscoveryFailure(errors.New("omp models --json exited 1")) })
	if notices != 0 {
		t.Fatalf("notices = %d", notices)
	}
}

func ptr[T any](v T) *T { return &v }
