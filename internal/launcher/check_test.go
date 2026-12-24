package launcher_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckFailsWhenOmpNeverReady(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "omp")
	script := `#!/bin/sh
if [ "$1" = "--version" ]; then echo "omp/18.12.6"; exit 0; fi
if [ "$1" = "models" ]; then echo '[]'; exit 0; fi
echo "Error: simulated startup failure." >&2
exit 2
`
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := runBinary(t, map[string]string{
		"OMP_PATH":             fake,
		"OMPT3_DELEGATE_TASKS": "1",
		"OMPT3_MAX_SUBAGENTS":  "",
		"HOME":                 dir,
		"XDG_CACHE_HOME":       filepath.Join(dir, "cache"),
		"XDG_STATE_HOME":       filepath.Join(dir, "state"),
		"PI_CODING_AGENT_DIR":  filepath.Join(dir, "agent"),
	}, "--check")
	if code != 1 {
		t.Fatalf("exit = %d\nstdout=%s\nstderr=%s", code, out, errOut)
	}
	if !strings.Contains(errOut, `[FAIL] Launch shape "--mode rpc --no-session --offline --no-extensions --no-tools": Error: simulated startup failure.`) ||
		!strings.Contains(errOut, `[FAIL] Launch shape "--mode rpc --no-session":`) {
		t.Fatalf("stderr = %s", errOut)
	}
	if strings.Contains(out, "[PASS] Launch shape") || strings.Contains(errOut, "[PASS] Launch shape") {
		t.Fatalf("launch shape reported PASS: out=%s err=%s", out, errOut)
	}
	if !strings.Contains(errOut, "[FAIL] Contract: ready frame") {
		t.Fatalf("contract failure missing: %s", errOut)
	}
	if strings.Contains(out, "[PASS] Contract") {
		t.Fatalf("contract pass leaked: %s", out)
	}
}

func TestCheckAllPassesWithFakeOmp(t *testing.T) {
	dir := t.TempDir()
	fake := writeFakeOmp(t, fakeOmpScript, 0o755)
	out, errOut, code := runBinary(t, map[string]string{
		"OMP_PATH":                         fake,
		"OMPT3_DELEGATE_TASKS":             "1",
		"OMPT3_MAX_SUBAGENTS":              "",
		"OMPT3_SUBAGENT_ALLOWED_MODELS":    "",
		"OMPT3_SUBAGENT_DISALLOWED_MODELS": "",
		"HOME":                             dir,
		"XDG_CACHE_HOME":                   filepath.Join(dir, "cache"),
		"XDG_STATE_HOME":                   filepath.Join(dir, "state"),
		"PI_CODING_AGENT_DIR":              filepath.Join(dir, "agent"),
	}, "--check")
	if code != 0 {
		t.Fatalf("exit = %d\nstdout=%s\nstderr=%s", code, out, errOut)
	}
	for _, want := range []string{
		"[PASS] OMP binary found at:",
		"[PASS] Model catalog discovery succeeded: 2 models discovered.",
		"Safe payload size:",
		"[PASS] Usage Dashboard session bridge verified.",
		"[INFO] Self-update channel:",
		`[PASS] Launch shape "--mode rpc --no-session --offline --no-extensions --no-tools": reached ready`,
		`[PASS] Launch shape "--mode rpc --no-session": reached ready`,
		"[PASS] Contract: ready frame",
		"[PASS] Contract: subagent subscription accepted (accepted)",
		"[PASS] Contract: get_commands answer",
		"[PASS] Contract: get_state answer (settle probe fields present)",
		"[PASS] Contract: get_available_models answer",
		"[PASS] Contract: get_session_stats answer (session stats present)",
		"[PASS] Contract: get_last_assistant_text answer (last assistant text answer present)",
		"[PASS] Contract: shutdown on stdin EOF (exit code 0)",
		"All checks passed! gomp-t3 is ready for T3 Code.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout missing %q\nstdout=%s\nstderr=%s", want, out, errOut)
		}
	}
}
