package commands

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveSkillPathAndEnrichment(t *testing.T) {
	root := t.TempDir()
	skillFile := filepath.Join(root, ".agents", "skills", "beta", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(skillFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skillFile, []byte("---\nname: beta\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ResolveSkillPath("skill:beta", root); got == nil || got.Path != skillFile || got.Scope != "project" {
		t.Fatalf("resolve = %+v", got)
	}
	if got := ResolveSkillPath("does-not-exist-anywhere", root); got != nil {
		t.Fatalf("missing = %+v", got)
	}
	b := NewCommandBridge(root, 0)
	res := b.HandleDownstreamFrame(`{"type":"available_commands_update","commands":[
		{"name":"skill:beta","description":"Beta skill","source":"skill"},
		{"name":"skill:ghost","description":"Not on disk","source":"skill"},
		{"name":"model","description":"Show model","source":"builtin","input":{"hint":"arguments"}}
	]}`)
	if !res.Handled {
		t.Fatal("push not handled")
	}
	cached := b.Commands()
	if cached[0]["path"] != skillFile {
		t.Fatalf("path = %v", cached[0]["path"])
	}
	info, _ := cached[0]["sourceInfo"].(map[string]any)
	if info["path"] != skillFile || info["scope"] != "project" {
		t.Fatalf("sourceInfo = %v", info)
	}
	if _, has := cached[1]["path"]; has {
		t.Fatal("unresolvable skill got a path")
	}
	out := b.Translate(cached)
	if out[0]["path"] != skillFile {
		t.Fatal("translate dropped path")
	}
	in, _ := out[2]["input"].(map[string]any)
	if in["hint"] != "arguments" {
		t.Fatalf("input = %v", out[2]["input"])
	}
	if _, has := out[1]["path"]; has {
		t.Fatal("translate invented path")
	}
}
