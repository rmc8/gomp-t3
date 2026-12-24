package extensioncompat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rmc8/gomp-t3/internal/policy"
)

func TestAdaptRewritesT3Extension(t *testing.T) {
	clearPolicyEnv(t)
	dir := t.TempDir()
	cachePath := filepath.Join(t.TempDir(), "compat.ts")
	original := writeT3Extension(t, dir)
	res, err := AdaptT3ExtensionArgs([]string{"--mode", "rpc-ui", "--extension", original}, AdaptOptions{CachePath: cachePath, Log: func(string) {}})
	if err != nil {
		t.Fatal(err)
	}
	if res.ExtensionPath != cachePath {
		t.Fatalf("extensionPath = %q", res.ExtensionPath)
	}
	wantArgs := []string{"--mode", "rpc-ui", "--extension", cachePath}
	if strings.Join(res.Args, "\x00") != strings.Join(wantArgs, "\x00") {
		t.Fatalf("args = %v", res.Args)
	}
	adapted, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(adapted), GetCommandsMarker) {
		t.Fatal("marker not replaced")
	}
	if !strings.Contains(string(adapted), GetCommandsReplacement()) {
		t.Fatal("replacement missing")
	}
	if !strings.Contains(string(adapted), "const path = command.sourceInfo.path;") {
		t.Fatal("rest not preserved")
	}
	orig, _ := os.ReadFile(original)
	if !strings.Contains(string(orig), GetCommandsMarker) {
		t.Fatal("original mutated")
	}
}

func TestAdaptExtensionEqualsAndOtherExtensions(t *testing.T) {
	clearPolicyEnv(t)
	dir := t.TempDir()
	cachePath := filepath.Join(t.TempDir(), "compat.ts")
	t3 := writeT3Extension(t, dir)
	other := filepath.Join(dir, "my-own-extension.ts")
	if err := os.WriteFile(other, []byte("export default function mine(pi) {}"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := AdaptT3ExtensionArgs([]string{"--extension=" + t3, "--extension", other}, AdaptOptions{CachePath: cachePath, Log: func(string) {}})
	if err != nil {
		t.Fatal(err)
	}
	if res.ExtensionPath != cachePath {
		t.Fatal("not adapted")
	}
	want := []string{"--extension=" + cachePath, "--extension", other}
	if strings.Join(res.Args, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("args = %v", res.Args)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(cachePath), "my-own-extension.ts")); !os.IsNotExist(err) {
		t.Fatal("other extension copied")
	}
	for _, flag := range []string{"-e", "-e=", "--hook", "--hook="} {
		var args []string
		if strings.HasSuffix(flag, "=") {
			args = []string{flag + t3}
		} else {
			args = []string{flag, t3}
		}
		res, err := AdaptT3ExtensionArgs(args, AdaptOptions{CachePath: cachePath})
		if err != nil || res.ExtensionPath != cachePath {
			t.Errorf("flag %s: res=%+v err=%v", flag, res, err)
		}
	}
}

func TestAdaptDriftAndUnreadable(t *testing.T) {
	clearPolicyEnv(t)
	dir := t.TempDir()
	cachePath := filepath.Join(t.TempDir(), "compat.ts")
	drifted := filepath.Join(dir, T3ExtensionBasename)
	if err := os.WriteFile(drifted, []byte("export default async function t3McpExtension(pi) { pi.getCommands(); }"), 0o644); err != nil {
		t.Fatal(err)
	}
	var warnings []string
	res, err := AdaptT3ExtensionArgs([]string{"--extension", drifted}, AdaptOptions{CachePath: cachePath, Log: func(m string) { warnings = append(warnings, m) }})
	if err != nil {
		t.Fatal(err)
	}
	if res.ExtensionPath != "" || len(warnings) != 1 || !strings.Contains(warnings[0], "no longer matches the known source") {
		t.Fatalf("drift: res=%+v warnings=%v", res, warnings)
	}
	if _, err := os.Stat(cachePath); !os.IsNotExist(err) {
		t.Fatal("drift should not write cache")
	}
	if res.Args[1] != drifted {
		t.Fatalf("args = %v", res.Args)
	}

	missing := filepath.Join(t.TempDir(), T3ExtensionBasename)
	warnings = nil
	res, err = AdaptT3ExtensionArgs([]string{"--extension", missing}, AdaptOptions{CachePath: cachePath, Log: func(m string) { warnings = append(warnings, m) }})
	if err != nil {
		t.Fatal(err)
	}
	if res.ExtensionPath != "" || len(warnings) != 1 || !strings.Contains(warnings[0], "Cannot read T3 extension") {
		t.Fatalf("unreadable: res=%+v warnings=%v", res, warnings)
	}
}

func TestAdaptRepeatedAndDangling(t *testing.T) {
	clearPolicyEnv(t)
	dir := t.TempDir()
	cachePath := filepath.Join(t.TempDir(), "compat.ts")
	original := writeT3Extension(t, dir)
	if _, err := AdaptT3ExtensionArgs([]string{"--extension", original}, AdaptOptions{CachePath: cachePath, Log: func(string) {}}); err != nil {
		t.Fatal(err)
	}
	snapshot, _ := os.ReadFile(cachePath)
	if err := os.WriteFile(original, append(snapshot, []byte("x")...), 0o644); err != nil {
		t.Fatal(err)
	}
	// rewrite original with marker + tweak to check cache sync
	writeT3Extension(t, dir)
	f, _ := os.OpenFile(original, os.O_APPEND|os.O_WRONLY, 0o644)
	_, _ = f.WriteString("\n// upstream tweak\n")
	_ = f.Close()
	if _, err := AdaptT3ExtensionArgs([]string{"--extension", original}, AdaptOptions{CachePath: cachePath, Log: func(string) {}}); err != nil {
		t.Fatal(err)
	}
	updated, _ := os.ReadFile(cachePath)
	if string(updated) == string(snapshot) || !strings.Contains(string(updated), GetCommandsReplacement()) {
		t.Fatal("cache did not track source")
	}
	var warnings []string
	res, err := AdaptT3ExtensionArgs([]string{"--extension", "--no-title", "--extension", "/tmp/some-other.ts"}, AdaptOptions{CachePath: cachePath, Log: func(m string) { warnings = append(warnings, m) }})
	if err != nil || res.ExtensionPath != "" || len(warnings) != 0 {
		t.Fatalf("dangling: res=%+v err=%v warnings=%v", res, err, warnings)
	}
}

func TestDefaultCachePathHonorsXDGAndPolicySuffix(t *testing.T) {
	clearPolicyEnv(t)
	xdg := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", xdg)
	got := DefaultCachePath()
	want := filepath.Join(xdg, "omp-t3", "pi-t3-mcp-extension.compat.ts")
	if got != want {
		t.Fatalf("path = %s", got)
	}
	t.Setenv("XDG_CACHE_HOME", "")
	home, _ := os.UserHomeDir()
	want = filepath.Join(home, ".cache", "omp-t3", "pi-t3-mcp-extension.compat.ts")
	if got := DefaultCachePath(); got != want {
		t.Fatalf("default path = %s", got)
	}
	t.Setenv("XDG_CACHE_HOME", xdg)
	if os.Getenv("OMPT3_SUBAGENT_ALLOWED_MODELS") == "" && os.Getenv("OMPT3_SUBAGENT_DISALLOWED_MODELS") == "" {
		// clearPolicyEnv set both to empty strings: policy inactive, no suffix
		if strings.Contains(DefaultCachePath(), ".policy") {
			t.Fatal("inactive policy got suffix")
		}
	}
}

func TestPolicyAdaptationEnforcement(t *testing.T) {
	// Defaults are active.
	oldA, hadA := os.LookupEnv("OMPT3_SUBAGENT_ALLOWED_MODELS")
	oldD, hadD := os.LookupEnv("OMPT3_SUBAGENT_DISALLOWED_MODELS")
	_ = os.Unsetenv("OMPT3_SUBAGENT_ALLOWED_MODELS")
	_ = os.Unsetenv("OMPT3_SUBAGENT_DISALLOWED_MODELS")
	t.Cleanup(func() {
		if hadA {
			_ = os.Setenv("OMPT3_SUBAGENT_ALLOWED_MODELS", oldA)
		} else {
			_ = os.Unsetenv("OMPT3_SUBAGENT_ALLOWED_MODELS")
		}
		if hadD {
			_ = os.Setenv("OMPT3_SUBAGENT_DISALLOWED_MODELS", oldD)
		} else {
			_ = os.Unsetenv("OMPT3_SUBAGENT_DISALLOWED_MODELS")
		}
	})
	p, err := policy.FromEnv()
	if err != nil || !p.Active {
		t.Fatal("default policy not active")
	}
	dir := t.TempDir()
	original := filepath.Join(dir, T3ExtensionBasename)
	cachePath := filepath.Join(dir, "compat.ts")
	options := AdaptOptions{CachePath: cachePath, Policy: p, Log: func(string) {}}
	if _, err := AdaptT3ExtensionArgs([]string{"--extension", original}, options); err == nil || !strings.Contains(err.Error(), "cannot read T3 extension") {
		t.Fatalf("missing source err = %v", err)
	}
	for _, source := range []string{GetCommandsMarker, MCPClientMarker + MCPClientMarker} {
		if err := os.WriteFile(original, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := AdaptT3ExtensionArgs([]string{"--extension", original}, options); err == nil || !strings.Contains(err.Error(), "refusing an unguarded launch") {
			t.Fatalf("drift %q err = %v", source, err)
		}
	}
	// Skill-marker drift keeps the model guard.
	full := strings.Join([]string{
		"const client = createMcpClient(endpoint, token);",
		"const commands = [];",
	}, "\n")
	if err := os.WriteFile(original, []byte(full), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := AdaptT3ExtensionArgs([]string{"--extension", original}, options)
	if err != nil || res.ExtensionPath != cachePath {
		t.Fatalf("skill drift: %+v %v", res, err)
	}
	adapted, _ := os.ReadFile(cachePath)
	if !strings.Contains(string(adapted), "ompt3SubagentPolicy.checkTool") {
		t.Fatal("model guard not injected")
	}
	// Unwritable cache refuses.
	badCache := filepath.Join(original, "compat.ts")
	if _, err := AdaptT3ExtensionArgs([]string{"--extension", original}, AdaptOptions{CachePath: badCache, Policy: p, Log: func(string) {}}); err == nil || !strings.Contains(err.Error(), "cannot write T3 extension") {
		t.Fatalf("unwritable err = %v", err)
	}
}
