package cli

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestParseArgsStockRewrite(t *testing.T) {
	cleanEnv(t)
	cases := []struct {
		argv []string
		want []string
	}{
		{[]string{"--mode", "rpc", "--session", "abc-123"}, []string{"--mode", "rpc-ui", "--session", "abc-123"}},
		{[]string{"--mode=rpc", "--hide-thinking"}, []string{"--mode=rpc-ui", "--hide-thinking"}},
		{[]string{}, []string{"--mode", "rpc-ui"}},
		{[]string{"--session", "xyz", "--mode", "rpc", "--fork", "prev-1"}, []string{"--session", "xyz", "--mode", "rpc-ui", "--fork", "prev-1"}},
		{[]string{"--mode", "rpc", "--no-session", "--offline"}, []string{"--mode", "rpc-ui", "--no-session"}},
		{[]string{"--mode", "rpc", "--no-session"}, []string{"--mode", "rpc-ui", "--no-session"}},
		{[]string{"--mode", "rpc", "--no-session", "--offline", "--no-extensions", "--no-tools"}, []string{"--mode", "rpc-ui", "--no-session", "--no-extensions", "--no-tools"}},
	}
	for _, c := range cases {
		p, err := ParseArgs(c.argv)
		if err != nil {
			t.Fatalf("ParseArgs(%v): %v", c.argv, err)
		}
		if p.Action != "proxy" || !reflect.DeepEqual(p.OmpArgs, c.want) {
			t.Errorf("ParseArgs(%v) = %v, want %v", c.argv, p.OmpArgs, c.want)
		}
	}
}

func TestParseArgsHelperFlags(t *testing.T) {
	cleanEnv(t)
	for _, c := range []struct {
		argv []string
		want string
	}{
		{[]string{"--version"}, "version"},
		{[]string{"-v"}, "version"},
		{[]string{"--help"}, "help"},
		{[]string{"--check"}, "check"},
		{[]string{"--setup-symlink"}, "setup-symlink"},
		{[]string{"-v", "--help"}, "version"},
		{[]string{"update", "--yes"}, "update"},
	} {
		p, err := ParseArgs(c.argv)
		if err != nil || p.Action != c.want {
			t.Errorf("ParseArgs(%v) = %s, %v; want %s", c.argv, p.Action, err, c.want)
		}
	}
	for _, argv := range [][]string{
		{"--version", "extra"}, {"extra", "--check"}, {"--mode", "rpc", "--check"},
		{"-v", "--session", "abc"}, {"--setup-symlink", "--setup-symlink", "x"},
	} {
		if _, err := ParseArgs(argv); err == nil || !strings.Contains(err.Error(), "cannot be combined with other arguments") {
			t.Errorf("ParseArgs(%v) should refuse, got %v", argv, err)
		}
	}
}

func TestParseArgsDelegationDefaults(t *testing.T) {
	unsetEnv(t, "OMPT3_DELEGATE_TASKS")
	unsetEnv(t, "OMPT3_SUBAGENT_ALLOWED_MODELS")
	unsetEnv(t, "OMPT3_SUBAGENT_DISALLOWED_MODELS")
	t.Setenv("OMPT3_MAX_SUBAGENTS", "")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	p, err := ParseArgs([]string{"--mode", "rpc"})
	if err != nil {
		t.Fatal(err)
	}
	if !p.Delegation.InjectedTools {
		t.Fatal("default should inject tools")
	}
	joined := strings.Join(p.OmpArgs, "\x00")
	if !strings.Contains(joined, "--tools\x00"+strings.Join(DefaultTools, ",")) {
		t.Fatalf("missing default tools: %v", p.OmpArgs)
	}
	if !strings.Contains(joined, "--extension") {
		t.Fatalf("missing policy extension: %v", p.OmpArgs)
	}
	if !strings.Contains(joined, "Delegation policy") {
		t.Fatalf("missing delegation policy prompt")
	}
	if strings.Join(p.Delegation.FallbackArgs, "\x00") == joined {
		t.Fatal("fallback must not include injected tools")
	}
	noTools, err := ParseArgs([]string{"--mode", "rpc", "--no-tools"})
	if err != nil {
		t.Fatal(err)
	}
	if noTools.Delegation.InjectedTools {
		t.Fatal("--no-tools must not inject")
	}
	if slices.Contains(noTools.OmpArgs, "--tools") || slices.Contains(noTools.OmpArgs, "--extension") {
		t.Fatalf("--no-tools launch got injected args: %v", noTools.OmpArgs)
	}
	// Explicit --no-tools=false is a normal launch and keeps policy + default tools.
	noToolsFalse, err := ParseArgs([]string{"--mode", "rpc", "--no-tools=false"})
	if err != nil {
		t.Fatal(err)
	}
	if !noToolsFalse.Delegation.InjectedTools || !slices.Contains(noToolsFalse.OmpArgs, "--extension") {
		t.Fatalf("--no-tools=false dropped policy/tools: %v", noToolsFalse.OmpArgs)
	}
}

func TestParseArgsRefusesNoToolsWithTaskWhilePolicyActive(t *testing.T) {
	t.Setenv("OMPT3_DELEGATE_TASKS", "0")
	unsetEnv(t, "OMPT3_SUBAGENT_ALLOWED_MODELS")
	unsetEnv(t, "OMPT3_SUBAGENT_DISALLOWED_MODELS")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, argv := range [][]string{
		{"--no-tools", "--tools", "read,task"},
		{"--no-tools=true", "--tools", "read,task"},
		{"--no-tools", "--tools=read,task"},
		{"--no-tools", "--tools", "read", "--tools", "bash,task"},
		{"--no-tools", "--tools", "read, task"},
		{"--no-tools", "-t", "read,task"},
		{"--no-tools", "-t=read,task"},
		{"-nt", "--tools", "read,task"},
		{"-nt=true", "-t=read,task"},
		{"--no-builtin-tools", "--tools=read,task"},
		{"-nbt", "--tools", "read,task"},
	} {
		if _, err := ParseArgs(argv); err == nil || !strings.Contains(err.Error(), "--no-tools cannot enforce the subagent model policy") {
			t.Errorf("ParseArgs(%v) should refuse: %v", argv, err)
		}
	}
	// Policy off: passes through unchanged.
	t.Setenv("OMPT3_SUBAGENT_ALLOWED_MODELS", "")
	t.Setenv("OMPT3_SUBAGENT_DISALLOWED_MODELS", "")
	p, err := ParseArgs([]string{"--no-tools", "--tools", "read,task"})
	if err != nil {
		t.Fatalf("policy off should pass: %v", err)
	}
	want := []string{"--mode", "rpc-ui", "--no-tools", "--tools", "read,task"}
	if !reflect.DeepEqual(p.OmpArgs, want) {
		t.Fatalf("got %v want %v", p.OmpArgs, want)
	}
}

func TestParseArgsExplicitToolsPreserved(t *testing.T) {
	t.Setenv("OMPT3_DELEGATE_TASKS", "0")
	t.Setenv("OMPT3_SUBAGENT_ALLOWED_MODELS", "")
	t.Setenv("OMPT3_SUBAGENT_DISALLOWED_MODELS", "")
	t.Setenv("OMPT3_MAX_SUBAGENTS", "")
	for _, argv := range [][]string{
		{"--tools", "read,missing"},
		{"--tools=read,missing"},
		{"-t", "read,missing"},
		{"-t=read,missing"},
		{"--exclude-tools", "missing"},
		{"--exclude-tools=missing"},
		{"-xt", "missing"},
		{"-xt=missing"},
	} {
		p, err := ParseArgs(argv)
		if err != nil {
			t.Fatal(err)
		}
		if p.Delegation.InjectedTools {
			t.Fatal("explicit tools should not inject")
		}
		found := false
		for _, a := range p.OmpArgs {
			if a == "--tools" || strings.HasPrefix(a, "--tools=") || a == "-t" || strings.HasPrefix(a, "-t=") ||
				a == "--exclude-tools" || strings.HasPrefix(a, "--exclude-tools=") || a == "-xt" || strings.HasPrefix(a, "-xt=") {
				found = true
			}
		}
		if !found {
			t.Fatalf("explicit tools lost: %v", p.OmpArgs)
		}
	}
}
