package updater

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckoutGuidanceOnly(t *testing.T) {
	checkout := filepath.Join(t.TempDir(), "checkout", "omp-t3")
	info := DetectInstallChannel(DetectOptions{ExecPath: checkout})
	if info.Channel != "checkout" || info.Realpath != checkout {
		t.Fatalf("info = %+v", info)
	}
	if cmd := ChannelUpdateCommand("checkout"); cmd != "git -C <checkout> pull && go build ./cmd/gomp-t3" {
		t.Fatalf("checkout command = %q", cmd)
	}
	result := UpdateSelf(UpdateOptions{ExecPath: checkout})
	if result.ExitCode != 0 || result.Ran || result.Channel != "checkout" {
		t.Fatalf("result = %+v", result)
	}
	text := strings.Join(result.Lines, "\n")
	if !strings.Contains(text, "Nothing was changed") || !strings.Contains(text, "go build ./cmd/gomp-t3") {
		t.Fatalf("lines = %q", text)
	}
	yr := UpdateSelf(UpdateOptions{Run: true, ExecPath: checkout})
	if yr.Ran || yr.ExitCode != 0 {
		t.Fatalf("yes on checkout should stay advisory: %+v", yr)
	}
}

func TestHomebrewDetection(t *testing.T) {
	info := DetectInstallChannel(DetectOptions{ExecPath: "/opt/homebrew/bin/gomp-t3"})
	if info.Channel != "homebrew" {
		t.Fatalf("channel = %s", info.Channel)
	}
	if cmd := ChannelUpdateCommand("homebrew"); cmd != "brew upgrade rmc8/gomp-t3/gomp-t3" {
		t.Fatalf("command = %q", cmd)
	}
	prefix := filepath.Join(t.TempDir(), "fake-homebrew")
	if err := os.MkdirAll(filepath.Join(prefix, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(prefix, "bin", "omp-t3")
	if err := os.WriteFile(target, []byte("// fake\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOMEBREW_PREFIX", prefix)
	if info := DetectInstallChannel(DetectOptions{ExecPath: target}); info.Channel != "homebrew" {
		t.Fatalf("HOMEBREW_PREFIX channel = %s", info.Channel)
	}
	t.Setenv("HOMEBREW_PREFIX", filepath.Join(prefix, "nonexistent-prefix"))
	if info := DetectInstallChannel(DetectOptions{ExecPath: target}); info.Channel != "checkout" {
		t.Fatalf("nonexistent prefix channel = %s", info.Channel)
	}
}

func TestUpdateSelfYesRunsPackageManager(t *testing.T) {
	var calls [][]string
	result := UpdateSelf(UpdateOptions{
		Run:      true,
		ExecPath: "/opt/homebrew/bin/gomp-t3",
		Spawn: func(name string, args []string) (int, error) {
			calls = append(calls, append([]string{name}, args...))
			return 0, nil
		},
	})
	if !result.Ran || result.ExitCode != 0 {
		t.Fatalf("result = %+v", result)
	}
	if len(calls) != 1 || strings.Join(calls[0], " ") != "brew upgrade rmc8/gomp-t3/gomp-t3" {
		t.Fatalf("calls = %v", calls)
	}
	if !strings.Contains(strings.Join(result.Lines, "\n"), "Updated via brew.") {
		t.Fatalf("lines = %q", result.Lines)
	}
	failed := UpdateSelf(UpdateOptions{
		Run:      true,
		ExecPath: "/opt/homebrew/bin/gomp-t3",
		Spawn:    func(string, []string) (int, error) { return 1, nil },
	})
	if failed.ExitCode != 1 || !strings.Contains(strings.Join(failed.Lines, "\n"), "exited 1") {
		t.Fatalf("failed = %+v", failed)
	}
}

func TestNoopGuidance(t *testing.T) {
	result := UpdateSelf(UpdateOptions{ExecPath: "/opt/homebrew/bin/gomp-t3"})
	if result.Ran || result.ExitCode != 0 || result.Channel != "homebrew" {
		t.Fatalf("result = %+v", result)
	}
	text := strings.Join(result.Lines, "\n")
	if !strings.Contains(text, "safe no-op") || !strings.Contains(text, "brew upgrade rmc8/gomp-t3/gomp-t3") {
		t.Fatalf("text = %q", text)
	}
}
