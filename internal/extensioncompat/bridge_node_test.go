package extensioncompat

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rmc8/gomp-t3/internal/policy"
)

// Verifies the adapted bridge wrapper actually blocks denied calls and passes
// allowed ones through when executed by Node. Skipped when Node is absent.
func TestAdaptedBridgeRunsInNode(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	original := filepath.Join(dir, T3ExtensionBasename)
	fixture := strings.Join([]string{
		"function createMcpClient() { return { callTool: async (...args) => { calls.push(args); return { content: [], structuredContent: { ok: true } }; } }; }",
		"async function start() {",
		"  const endpoint = \"mock\", token = \"mock\";",
		"  const pi = { getCommands: () => [] };",
		"  " + GetCommandsMarker,
		"  " + MCPClientMarker,
		"  return client;",
		"}",
		"module.exports = start();",
	}, "\n")
	if err := os.WriteFile(original, []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}
	cachePath := filepath.Join(dir, "compat.js")
	p, err := policy.FromLookup(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	res, err := AdaptT3ExtensionArgs([]string{"--extension", original}, AdaptOptions{CachePath: cachePath, Policy: p, Log: func(string) {}})
	if err != nil {
		t.Fatal(err)
	}
	if res.ExtensionPath != cachePath {
		t.Fatalf("adaptation failed: %+v", res)
	}
	adapted, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	harness := "const calls = [];\nglobal.calls = calls;\n" + string(adapted) + `
(async () => {
  const client = await module.exports;
  const blocked = await client.callTool("delegate_task", { target: { model: "gpt-5-sol" } });
  if (!blocked.isError || !/Subagent model policy/.test(blocked.content[0].text)) throw new Error("denied call not blocked");
  if (calls.length !== 0) throw new Error("blocked call reached MCP");
  const params = { task: "work", target: { providerInstanceId: "pi", model: "glm-5.3-flash", options: { thinking: "max" } }, isolation: "worktree" };
  const ok = await client.callTool("delegate_task", params, "sig");
  if (!ok.structuredContent || ok.structuredContent.ok !== true) throw new Error("allowed call failed");
  if (calls.length !== 1 || calls[0][0] !== "delegate_task" || calls[0][1].target.model !== "glm-5.3-flash") throw new Error("allowed call args changed");
  await client.callTool("task_status", {});
  if (calls.length !== 2) throw new Error("ordinary tool blocked");
  console.log("ok");
})().catch((e) => { console.error(e); process.exit(1); });
`
	script := filepath.Join(dir, "run.js")
	if err := os.WriteFile(script, []byte(harness), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, script)
	env := make([]string, 0, len(os.Environ()))
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "OMPT3_SUBAGENT_ALLOWED_MODELS=") || strings.HasPrefix(entry, "OMPT3_SUBAGENT_DISALLOWED_MODELS=") {
			continue
		}
		env = append(env, entry)
	}
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "ok" {
		t.Fatalf("node run failed: %v output=%s", err, out)
	}
}
