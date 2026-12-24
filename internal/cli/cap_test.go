package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSubagentCapArgs(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("OMPT3_DELEGATE_TASKS", "0")
	t.Setenv("OMPT3_SUBAGENT_ALLOWED_MODELS", "")
	t.Setenv("OMPT3_SUBAGENT_DISALLOWED_MODELS", "")
	if args := SubagentCapArgs(""); len(args) != 0 {
		t.Fatalf("empty cap injected %v", args)
	}
	args := SubagentCapArgs("2")
	overlay := SubagentOverlayPath(2)
	if !reflect.DeepEqual(args, []string{"--config", overlay}) {
		t.Fatalf("args = %v", args)
	}
	data, err := os.ReadFile(overlay)
	if err != nil || string(data) != "task:\n  maxConcurrency: 2\n" {
		t.Fatalf("overlay %q err %v", data, err)
	}
	for _, bad := range []string{"0", "-3", "2.5", "abc", "0x10", "1e3", " 5 ", "5\n"} {
		if got := SubagentCapArgs(bad); len(got) != 0 {
			t.Errorf("bad cap %q injected %v", bad, got)
		}
	}
	if SubagentOverlayPath(2) == SubagentOverlayPath(5) {
		t.Fatal("distinct caps share overlay")
	}
	t.Setenv("OMPT3_MAX_SUBAGENTS", "2")
	p, err := ParseArgs([]string{"--mode", "rpc"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--mode", "rpc-ui", "--config", overlay}
	if !reflect.DeepEqual(p.OmpArgs, want) {
		t.Fatalf("cap parse args = %v want %v", p.OmpArgs, want)
	}
	if !reflect.DeepEqual(p.Delegation.FallbackArgs, want) {
		t.Fatalf("cap fallback args = %v want %v", p.Delegation.FallbackArgs, want)
	}
}

func TestSubagentCapUnwritableCache(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CACHE_HOME", blocker)
	if got := SubagentCapArgs("2"); len(got) != 0 {
		t.Fatalf("unwritable cache injected %v", got)
	}
}
