package policy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func lookupFromMap(m map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		v, ok := m[name]
		return v, ok
	}
}

func TestDefaultsActive(t *testing.T) {
	p, err := FromLookup(lookupFromMap(map[string]string{}))
	if err != nil {
		t.Fatal(err)
	}
	if !p.Active {
		t.Fatal("defaults should be active")
	}
	if len(p.Allowed) != 3 || len(p.Disallowed) != 4 {
		t.Fatalf("allowed=%v disallowed=%v", p.Allowed, p.Disallowed)
	}
	if p.CheckModel("glm-5.3-flash") != "" {
		t.Fatal("allowed model rejected")
	}
	if p.CheckModel("openrouter/z-ai/glm-5.3-flash") != "" {
		t.Fatal("unqualified allow rule should match final name")
	}
	if p.CheckModel("glm-5.3") == "" {
		t.Fatal("deny should win")
	}
	if p.CheckModel("gpt-5-sol") == "" {
		t.Fatal("wildcard deny should match")
	}
	if p.CheckModel("some-opus-model") == "" {
		t.Fatal("*opus* should match")
	}
	if p.CheckModel("glm-5.3:batch") == "" {
		t.Fatal("glm-5.3:* should match")
	}
	if p.CheckModel("") == "" || p.CheckModel(" glm-5.3-flash") == "" {
		t.Fatal("invalid model must be rejected")
	}
	if p.CheckModel("glm-5.3-flashx") == "" {
		t.Fatal("unlisted model should be rejected while allow list active")
	}
	if p.CheckModel("zai/glm-5.3-flash") != "" {
		t.Fatal("unqualified allow should match the final name under any provider")
	}
	qualified, err := FromLookup(lookupFromMap(map[string]string{
		"OMPT3_SUBAGENT_ALLOWED_MODELS":    "zai/glm-5.3-flash",
		"OMPT3_SUBAGENT_DISALLOWED_MODELS": "",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if qualified.CheckModel("zai/glm-5.3-flash") != "" {
		t.Fatal("qualified allow should match the full id")
	}
	if qualified.CheckModel("other/glm-5.3-flash") == "" {
		t.Fatal("qualified rule should restrict the provider")
	}
	if p.CheckTool("task", nil) == "" {
		t.Fatal("native task must be blocked")
	}
	if p.CheckTool("mcp__t3_code__delegate_task", map[string]any{"target": map[string]any{"model": "glm-5.3-flash"}}) != "" {
		t.Fatal("allowed delegation rejected")
	}
	if p.CheckTool("delegate_task", map[string]any{"target": map[string]any{"model": "opus"}}) == "" {
		t.Fatal("denied delegation allowed")
	}
	if p.CheckTool("read", nil) != "" {
		t.Fatal("other tools unaffected")
	}
	if !strings.Contains(p.Prompt, "## Subagent model policy (enforced by gomp-t3)") ||
		!strings.Contains(p.Prompt, "Allowed: glm-5.3-flash, gemini-3.8-flash, deepseek-v4.1-flash.") {
		t.Fatalf("prompt = %q", p.Prompt)
	}
}

func TestClearingAndMalformedLists(t *testing.T) {
	p, err := FromLookup(lookupFromMap(map[string]string{
		"OMPT3_SUBAGENT_ALLOWED_MODELS":    "",
		"OMPT3_SUBAGENT_DISALLOWED_MODELS": "",
	}))
	if err != nil || p.Active || p.Prompt != "" {
		t.Fatalf("both empty should deactivate: active=%v err=%v prompt=%q", p.Active, err, p.Prompt)
	}
	p, err = FromLookup(lookupFromMap(map[string]string{
		"OMPT3_SUBAGENT_ALLOWED_MODELS":    "",
		"OMPT3_SUBAGENT_DISALLOWED_MODELS": "gpt-*",
	}))
	if err != nil || !p.Active || len(p.Allowed) != 0 || len(p.Disallowed) != 1 {
		t.Fatalf("allow empty deny active: %+v err=%v", p, err)
	}
	if p.CheckModel("any-explicit") != "" {
		t.Fatal("empty allowlist permits any non-denied explicit model")
	}
	if p.CheckModel("gpt-5") == "" {
		t.Fatal("deny still applies")
	}
	if p.CheckModel("my-gpt-model") != "" {
		t.Fatal("unqualified anchored rule only matches the whole final name")
	}
	for _, bad := range []string{"glm-5.3-flash,", " GLM 5.3 Flash ", "a,,b"} {
		if _, err := FromLookup(lookupFromMap(map[string]string{"OMPT3_SUBAGENT_ALLOWED_MODELS": bad})); err == nil {
			t.Errorf("bad list %q should fail", bad)
		}
	}
	// Whitespace around entries is ignored and duplicates collapse.
	p, err = FromLookup(lookupFromMap(map[string]string{"OMPT3_SUBAGENT_ALLOWED_MODELS": " a , b , a "}))
	if err != nil || len(p.Allowed) != 2 || p.Allowed[0] != "a" {
		t.Fatalf("trim/dedupe: %+v err=%v", p, err)
	}
}

func TestPolicyRuntimeSourceAndExtensionArgs(t *testing.T) {
	src := PolicyRuntimeSource()
	if !strings.HasPrefix(src, "const ompt3SubagentPolicy = (function createSubagentPolicy(env = process.env) {") ||
		!strings.HasSuffix(src, "})(process.env);") {
		t.Fatalf("runtime source malformed: %q", src[:80])
	}
	if !strings.Contains(src, "checkTool") || !strings.Contains(src, "delegate_task") {
		t.Fatal("runtime source missing policy logic")
	}
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	p, _ := FromLookup(lookupFromMap(map[string]string{}))
	args, err := SubagentPolicyArgs(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(args) != 2 || args[0] != "--extension" {
		t.Fatalf("args = %v", args)
	}
	data, err := os.ReadFile(args[1])
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "export default function ompT3SubagentPolicy(pi)") ||
		!strings.Contains(text, "pi.on(\"tool_call\"") ||
		!strings.Contains(text, "const ompt3SubagentPolicy = (") {
		t.Fatalf("extension source malformed")
	}
	if filepath.Base(args[1]) == "subagent-policy.ts" || !strings.HasPrefix(filepath.Base(args[1]), "subagent-policy-") {
		t.Fatalf("expected content-addressed file, got %s", args[1])
	}
	p2, _ := FromLookup(lookupFromMap(map[string]string{
		"OMPT3_SUBAGENT_ALLOWED_MODELS": "", "OMPT3_SUBAGENT_DISALLOWED_MODELS": "",
	}))
	if args, err := SubagentPolicyArgs(p2); err != nil || len(args) != 0 {
		t.Fatalf("inactive policy should inject nothing: %v %v", args, err)
	}
}
