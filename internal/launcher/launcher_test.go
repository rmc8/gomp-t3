package launcher_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestVersionHelpUpdate(t *testing.T) {
	out, _, code := runBinary(t, map[string]string{}, "--version")
	if code != 0 {
		t.Fatalf("--version exit = %d", code)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 2 || lines[0] != "1.8.0" || lines[1] != "gomp-t3 1.8.0 (Pi-compatible shim)" {
		t.Fatalf("version output = %q", out)
	}
	help, _, code := runBinary(t, map[string]string{}, "--help")
	if code != 0 || !strings.Contains(help, "gomp-t3 - Out-of-process stdio RPC translator") || strings.Contains(help, " omp-t3 ") {
		t.Fatalf("help output = %q", help)
	}
	upd, _, code := runBinary(t, map[string]string{"HOME": t.TempDir()}, "update", "--self")
	if code != 0 || !strings.Contains(upd, "gomp-t3 self-update (install channel: checkout)") || !strings.Contains(upd, "Nothing was changed.") {
		t.Fatalf("update output = %q code=%d", upd, code)
	}
}

func TestLauncherPrunesSingleRejectedBuiltin(t *testing.T) {
	res := runLauncher(t, "single", []string{"--append-system-prompt", "USER RULE"}, nil)
	if !strings.Contains(res.stdout, `"type":"ready"`) {
		t.Fatalf("no ready; stderr=%s", res.stderr)
	}
	final := res.launches[len(res.launches)-1]
	tools, ok := toolsArg(final)
	if !ok {
		t.Fatalf("enforced tools missing: %v", final)
	}
	if strings.Contains(tools, "lsp") || strings.Contains(tools, "task") {
		t.Fatalf("tools not pruned: %s", tools)
	}
	if !hasArg(final, func(a string) bool { return strings.Contains(a, "USER RULE") }) {
		t.Fatalf("user prompt lost: %v", final)
	}
	if strings.Contains(res.stderr, "degraded") {
		t.Fatalf("unexpected degraded: %s", res.stderr)
	}
}

func TestLauncherFallsBackWhenAllRejected(t *testing.T) {
	res := runLauncher(t, "all", []string{"--append-system-prompt=USER RULE"}, nil)
	if !strings.Contains(res.stdout, `"type":"ready"`) {
		t.Fatalf("no ready; stderr=%s", res.stderr)
	}
	final := res.launches[len(res.launches)-1]
	if _, ok := toolsArg(final); ok {
		t.Fatalf("empty enforced list still launched: %v", final)
	}
	if !hasArg(final, func(a string) bool {
		return strings.HasPrefix(a, "--append-system-prompt=USER RULE\n\n") && strings.Contains(a, "Subagent model policy")
	}) {
		t.Fatalf("user prompt/ policy = %v", final)
	}
	if !hasArg(final, func(a string) bool { return a == "--extension" }) {
		t.Fatalf("missing policy extension: %v", final)
	}
	if hasArg(final, func(a string) bool { return strings.Contains(a, "Delegation policy") }) {
		t.Fatalf("delegation policy leaked into fallback")
	}
	if !strings.Contains(res.stderr, "degraded") {
		t.Fatalf("missing degraded warning: %s", res.stderr)
	}
}

func TestLauncherPreservesExplicitToolsWithoutProbing(t *testing.T) {
	for _, flags := range [][]string{{"--tools", "read,missing"}, {"--tools=read,missing"}} {
		args := append(append([]string{}, flags...), "--append-system-prompt", "USER RULE")
		res := runLauncher(t, "single", args, nil)
		if len(res.launches) != 1 {
			t.Fatalf("flags %v: launches=%v stderr=%s", flags, res.launches, res.stderr)
		}
		launch := res.launches[0]
		for _, flag := range flags {
			found := false
			for _, a := range launch {
				if a == flag {
					found = true
				}
			}
			if !found {
				t.Fatalf("flag %q lost: %v", flag, launch)
			}
		}
		if !hasArg(launch, func(a string) bool {
			return strings.HasPrefix(a, "USER RULE\n\n") && strings.Contains(a, "Subagent model policy")
		}) {
			t.Fatalf("policy not merged: %v", launch)
		}
		if strings.Contains(res.stderr, "degraded") {
			t.Fatalf("unexpected degraded: %s", res.stderr)
		}
	}
}

func TestLauncherSlowValidationAndLateRejectionAndPlural(t *testing.T) {
	slow := runLauncher(t, "slow", nil, nil)
	if !strings.Contains(slow.stdout, `"type":"ready"`) || len(slow.launches) != 3 {
		t.Fatalf("slow: launches=%d stderr=%s", len(slow.launches), slow.stderr)
	}
	late := runLauncher(t, "late-rejection", nil, nil)
	if !strings.Contains(late.stdout, `"type":"ready"`) || len(late.launches) != 3 {
		t.Fatalf("late: launches=%d stderr=%s", len(late.launches), late.stderr)
	}
	final := late.launches[len(late.launches)-1]
	tools, _ := toolsArg(final)
	if strings.Contains(tools, "lsp") {
		t.Fatalf("late rejection not pruned: %s", tools)
	}
	plural := runLauncher(t, "plural", nil, nil)
	if !strings.Contains(plural.stdout, `"type":"ready"`) {
		t.Fatalf("plural no ready: %s", plural.stderr)
	}
	final = plural.launches[len(plural.launches)-1]
	tools, _ = toolsArg(final)
	if strings.Contains(tools, "lsp") || strings.Contains(tools, "find") {
		t.Fatalf("plural not pruned: %s", tools)
	}
	if strings.Contains(plural.stderr, "degraded") {
		t.Fatalf("plural degraded: %s", plural.stderr)
	}
}

func TestLauncherEarlyExitDegrades(t *testing.T) {
	res := runLauncher(t, "early-exit", nil, nil)
	if !strings.Contains(res.stderr, "degraded") {
		t.Fatalf("stderr = %s", res.stderr)
	}
	final := res.launches[len(res.launches)-1]
	if _, ok := toolsArg(final); ok {
		t.Fatalf("fallback still has tools: %v", final)
	}
}

func TestLauncherNonExecutableOmp(t *testing.T) {
	dir := t.TempDir()
	fake := writeFakeOmp(t, fakeOmpScript, 0o644)
	bin := binaryPath(t)
	cmd := exec.Command(bin, "--mode", "rpc")
	cmd.Env = baseEnvWith(map[string]string{
		"OMP_PATH":             fake,
		"OMPT3_DELEGATE_TASKS": "1",
		"OMPT3_MAX_SUBAGENTS":  "",
		"HOME":                 dir,
		"XDG_CACHE_HOME":       filepath.Join(dir, "cache"),
		"XDG_STATE_HOME":       filepath.Join(dir, "state"),
		"PI_CODING_AGENT_DIR":  filepath.Join(dir, "agent"),
	})
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		t.Fatal("expected failure")
	}
	if !strings.Contains(stderr.String(), "degraded") || !strings.Contains(stderr.String(), "Failed to spawn omp child process") {
		t.Fatalf("stderr = %s", stderr.String())
	}
	if strings.Contains(stderr.String(), "Unhandled 'error' event") {
		t.Fatalf("stderr = %s", stderr.String())
	}
}

func TestLauncherInterruptDuringValidationKillsProbe(t *testing.T) {
	res := runLauncher(t, "interrupt", nil, nil)
	if len(res.launches) != 1 {
		t.Fatalf("launches = %d, want 1: %v stderr=%s signaled=%v exit=%d", len(res.launches), res.launches, res.stderr, res.signaled, res.exitCode)
	}
	if !res.signaled {
		t.Fatalf("launcher did not exit by signal: code=%d stderr=%s", res.exitCode, res.stderr)
	}
	if len(res.pids) != 1 {
		t.Fatalf("pids = %v", res.pids)
	}
	time.Sleep(50 * time.Millisecond)
	if err := syscall.Kill(res.pids[0], 0); err == nil {
		t.Fatalf("probe pid %d still alive", res.pids[0])
	}
}

func TestLauncherRefusesIncompatibleT3Bridge(t *testing.T) {
	dir := t.TempDir()
	ext := filepath.Join(dir, "pi-t3-mcp-extension.ts")
	if err := os.WriteFile(ext, []byte("export default function changedUpstream() {}"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := runLauncher(t, "single", []string{"--extension", ext}, nil)
	if !strings.Contains(res.stderr, "Launch refused: Cannot enforce subagent model policy") {
		t.Fatalf("stderr = %s", res.stderr)
	}
	if strings.Contains(res.stdout, `"type":"ready"`) {
		t.Fatalf("unguarded final launch started: %q", res.stdout)
	}
	if len(res.launches) != 2 {
		t.Fatalf("launches = %d want 2", len(res.launches))
	}
}

func TestLauncherRefusesMalformedModelListAndUnwritableCache(t *testing.T) {
	res := runLauncher(t, "none", nil, map[string]string{"OMPT3_SUBAGENT_ALLOWED_MODELS": "glm-5.3-flash,"})
	if len(res.launches) != 0 || !strings.Contains(res.stderr, "Launch refused: OMPT3_SUBAGENT_ALLOWED_MODELS") {
		t.Fatalf("malformed: launches=%v stderr=%s", res.launches, res.stderr)
	}
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	res = runLauncher(t, "none", nil, map[string]string{"XDG_CACHE_HOME": blocker})
	if len(res.launches) != 0 || !strings.Contains(res.stderr, "Launch refused:") {
		t.Fatalf("unwritable: launches=%v stderr=%s", res.launches, res.stderr)
	}
}

func TestLauncherStockRestoreAndNoTools(t *testing.T) {
	res := runLauncher(t, "none", []string{"--append-system-prompt", "USER RULE"}, map[string]string{
		"OMPT3_DELEGATE_TASKS":             "0",
		"OMPT3_SUBAGENT_ALLOWED_MODELS":    "",
		"OMPT3_SUBAGENT_DISALLOWED_MODELS": "",
	})
	if len(res.launches) != 1 {
		t.Fatalf("launches = %d stderr=%s", len(res.launches), res.stderr)
	}
	want := []string{"--mode", "rpc-ui", "--append-system-prompt", "USER RULE"}
	if fmt.Sprint(res.launches[0]) != fmt.Sprint(want) {
		t.Fatalf("stock args = %v want %v", res.launches[0], want)
	}

	noTools := runLauncher(t, "none", []string{"--no-session", "--offline", "--no-extensions", "--no-tools"}, map[string]string{
		"OMPT3_SUBAGENT_ALLOWED_MODELS":    "",
		"OMPT3_SUBAGENT_DISALLOWED_MODELS": "",
	})
	if len(noTools.launches) != 1 {
		t.Fatalf("no-tools launches = %d stderr=%s", len(noTools.launches), noTools.stderr)
	}
	wantNoTools := []string{"--mode", "rpc-ui", "--no-session", "--no-extensions", "--no-tools"}
	if fmt.Sprint(noTools.launches[0]) != fmt.Sprint(wantNoTools) {
		t.Fatalf("no-tools args = %v want %v", noTools.launches[0], wantNoTools)
	}
}

func TestLauncherAgentDirPassThroughAndDefault(t *testing.T) {
	custom := filepath.Join(t.TempDir(), "custom-agent")
	res := runLauncher(t, "none", nil, map[string]string{"PI_CODING_AGENT_DIR": custom})
	if len(res.agentDirs) == 0 || res.agentDirs[len(res.agentDirs)-1] != custom {
		t.Fatalf("agent dirs = %v", res.agentDirs)
	}
	// Use a fresh HOME and clear PI_CODING_AGENT_DIR.
	home := t.TempDir()
	res = runLauncher(t, "none", nil, map[string]string{"HOME": home, "PI_CODING_AGENT_DIR": "\x00unset"})
	want := filepath.Join(home, ".omp", "agent")
	if len(res.agentDirs) == 0 || res.agentDirs[len(res.agentDirs)-1] != want {
		t.Fatalf("default agent dir = %v want %s", res.agentDirs, want)
	}
}
