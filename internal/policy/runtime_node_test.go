package policy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Verifies the generated guard extension actually runs in Node (the runtime
// omp uses for TS extensions). Skipped when Node is absent.
func TestGeneratedExtensionRunsInNode(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	p, err := FromLookup(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	args, err := SubagentPolicyArgs(p)
	if err != nil {
		t.Fatal(err)
	}
	ext, err := os.ReadFile(args[1])
	if err != nil {
		t.Fatal(err)
	}
	runnable := strings.Replace(string(ext), "export default function ompT3SubagentPolicy", "function ompT3SubagentPolicy", 1)
	harness := runnable + `
let hook;
const pi = { on: (name, fn) => { if (name !== "tool_call") throw new Error("bad hook"); hook = fn; } };
ompT3SubagentPolicy(pi);
if (!hook) throw new Error("no hook");
if (hook({ toolName: "task", input: {} }).block !== true) throw new Error("task not blocked");
if (hook({ toolName: "mcp__t3_code__delegate_task", input: { target: { model: "glm-5.3-flash" } } }) !== undefined) throw new Error("allowed model blocked");
const denied = hook({ toolName: "mcp__t3-code__delegate_task", input: { target: { model: "gpt-5-sol" } } });
if (!denied || !/Subagent model policy/.test(denied.reason)) throw new Error("denied model not blocked");
console.log("ok");
`
	dir := t.TempDir()
	script := filepath.Join(dir, "guard.js")
	if err := os.WriteFile(script, []byte(harness), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, script).CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "ok" {
		t.Fatalf("node run failed: %v output=%s", err, out)
	}
}
