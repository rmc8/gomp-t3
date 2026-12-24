package contractprobe

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeLauncher(t *testing.T, script string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "fake-launcher")
	if err := os.WriteFile(file, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return file
}

func byName(results []Result) map[string]Result {
	out := map[string]Result{}
	for _, r := range results {
		out[r.Name] = r
	}
	return out
}

const happyLauncher = `#!/bin/sh
printf '%s\n' '{"type":"ready","protocolVersion":1}'
printf '%s\n' '{"type":"response","command":"set_subagent_subscription","success":true}'
while IFS= read -r line || [ -n "$line" ]; do
  case "$line" in
    *set_subagent_subscription*) printf '%s\n' '{"type":"response","command":"set_subagent_subscription","success":true}';;
    *ompt3-probe-1*) printf '%s\n' '{"type":"response","id":"ompt3-probe-1","success":true,"data":{"commands":[{"name":"context","source":"extension"}]}}';;
    *ompt3-probe-2*) printf '%s\n' '{"type":"response","id":"ompt3-probe-2","success":true,"data":{"isStreaming":false,"isCompacting":false,"queuedMessageCount":0,"pendingMessageCount":0}}';;
    *ompt3-probe-3*) printf '%s\n' '{"type":"response","id":"ompt3-probe-3","success":true,"models":[{"id":"glm-5.3-flash","name":"GLM 5.3 Flash","provider":"zai"}],"data":{"models":[{"id":"glm-5.3-flash","name":"GLM 5.3 Flash","provider":"zai"}]}}';;
    *ompt3-probe-4*) printf '%s\n' '{"type":"response","id":"ompt3-probe-4","success":true,"data":{"tokens":{"total":0}}}';;
    *ompt3-probe-5*) printf '%s\n' '{"type":"response","id":"ompt3-probe-5","success":true,"data":{}}';;
  esac
done
`

func TestProbeContractHappyPath(t *testing.T) {
	launcher := writeLauncher(t, happyLauncher)
	results := ProbeContract(Options{LauncherPath: launcher, TimeoutMs: 5000})
	if len(results) != len(CheckNames) {
		t.Fatalf("results = %+v", results)
	}
	for i, r := range results {
		if r.Name != CheckNames[i] || !r.OK {
			t.Errorf("result[%d] = %+v", i, r)
		}
	}
	m := byName(results)
	if !strings.Contains(m["ready frame"].Detail, "protocolVersion 1") {
		t.Fatalf("ready detail = %q", m["ready frame"].Detail)
	}
	if m["get_commands answer"].Detail != "1 commands" {
		t.Fatalf("commands detail = %q", m["get_commands answer"].Detail)
	}
	if m["get_available_models answer"].Detail == "" || !strings.Contains(m["get_available_models answer"].Detail, "1 models") {
		t.Fatalf("models detail = %q", m["get_available_models answer"].Detail)
	}
	if m["get_session_stats answer"].Detail != "session stats present" {
		t.Fatalf("stats detail = %q", m["get_session_stats answer"].Detail)
	}
	if m["get_last_assistant_text answer"].Detail != "last assistant text answer present" {
		t.Fatalf("last text detail = %q", m["get_last_assistant_text answer"].Detail)
	}
	if !strings.Contains(m["shutdown on stdin EOF"].Detail, "exit code 0") {
		t.Fatalf("shutdown detail = %q", m["shutdown on stdin EOF"].Detail)
	}
}

func TestProbeContractFailureDetails(t *testing.T) {
	script := `#!/bin/sh
printf '%s\n' '{"type":"ready","protocolVersion":1}'
printf '%s\n' '{"type":"response","command":"set_subagent_subscription","success":true}'
while IFS= read -r line || [ -n "$line" ]; do
  case "$line" in
    *set_subagent_subscription*) printf '%s\n' '{"type":"response","command":"set_subagent_subscription","success":true}';;
    *ompt3-probe-1*) printf '%s\n' '{"type":"response","id":"ompt3-probe-1","success":true,"data":{"commands":[{"name":"x","source":"bogus"}]}}';;
    *ompt3-probe-2*) printf '%s\n' '{"type":"response","id":"ompt3-probe-2","success":true,"data":{"isStreaming":false,"isCompacting":false,"queuedMessageCount":0}}';;
    *ompt3-probe-3*) printf '%s\n' '{"type":"response","id":"ompt3-probe-3","success":false}';;
    *ompt3-probe-4*) printf '%s\n' '{"type":"response","id":"ompt3-probe-4","success":true,"data":{"tokens":{"total":0}}}';;
    *ompt3-probe-5*) printf '%s\n' '{"type":"response","id":"ompt3-probe-5","success":true,"data":{}}';;
  esac
done
`
	results := ProbeContract(Options{LauncherPath: writeLauncher(t, script), TimeoutMs: 5000})
	m := byName(results)
	if m["get_commands answer"].OK || !strings.Contains(m["get_commands answer"].Detail, `command source "bogus" is not one of extension, prompt, skill`) {
		t.Errorf("commands = %+v", m["get_commands answer"])
	}
	if m["get_state answer"].OK || m["get_state answer"].Detail != "get_state data is missing pendingMessageCount" {
		t.Errorf("state = %+v", m["get_state answer"])
	}
	if m["get_available_models answer"].OK || m["get_available_models answer"].Detail != "get_available_models answer reports success false" {
		t.Errorf("models = %+v", m["get_available_models answer"])
	}
	if !m["shutdown on stdin EOF"].OK {
		t.Errorf("shutdown = %+v", m["shutdown on stdin EOF"])
	}
}

func TestProbeContractReadyMissingProtocolVersion(t *testing.T) {
	script := "#!/bin/sh\nprintf '%s\\n' '{\"type\":\"ready\"}'\nbuf=\"\"\nwhile IFS= read -r line || [ -n \"$line\" ]; do buf=\"$buf\"; done\nexit 0\n"
	results := ProbeContract(Options{LauncherPath: writeLauncher(t, script), TimeoutMs: 1000})
	m := byName(results)
	if m["ready frame"].OK || m["ready frame"].Detail != "ready frame has no numeric protocolVersion" {
		t.Fatalf("ready = %+v", m["ready frame"])
	}
	for _, name := range CheckNames[1 : len(CheckNames)-1] {
		if m[name].OK || m[name].Detail != "ready frame has no numeric protocolVersion" {
			t.Errorf("%s = %+v", name, m[name])
		}
	}
}

func TestProbeContractExitBeforeReady(t *testing.T) {
	script := "#!/bin/sh\necho boom >&2\nexit 3\n"
	results := ProbeContract(Options{LauncherPath: writeLauncher(t, script), TimeoutMs: 2000})
	m := byName(results)
	if m["ready frame"].OK || !strings.Contains(m["ready frame"].Detail, "exit code 3") || !strings.Contains(m["ready frame"].Detail, "stderr: boom") {
		t.Fatalf("ready = %+v", m["ready frame"])
	}
	if m["shutdown on stdin EOF"].OK || !strings.Contains(m["shutdown on stdin EOF"].Detail, "exit code 3") {
		t.Fatalf("shutdown = %+v", m["shutdown on stdin EOF"])
	}
}

func TestProbeContractTimeout(t *testing.T) {
	script := "#!/bin/sh\nexec sleep 5\n"
	start := time.Now()
	results := ProbeContract(Options{LauncherPath: writeLauncher(t, script), TimeoutMs: 150})
	elapsed := time.Since(start)
	if elapsed > 4*time.Second {
		t.Fatalf("probe took too long: %v", elapsed)
	}
	m := byName(results)
	if m["ready frame"].OK || !strings.HasPrefix(m["ready frame"].Detail, "timed out after") {
		t.Fatalf("ready = %+v", m["ready frame"])
	}
	for _, r := range results {
		if r.OK {
			t.Errorf("unexpected pass: %+v", r)
		}
	}
}

func TestProbeContractSpawnFailure(t *testing.T) {
	results := ProbeContract(Options{LauncherPath: "/nonexistent/launcher", TimeoutMs: 500})
	m := byName(results)
	if m["ready frame"].OK || !strings.Contains(m["ready frame"].Detail, "no such file") {
		t.Fatalf("ready = %+v", m["ready frame"])
	}
	if m["shutdown on stdin EOF"].OK || !strings.Contains(m["shutdown on stdin EOF"].Detail, "no such file") {
		t.Fatalf("shutdown = %+v", m["shutdown on stdin EOF"])
	}
}
