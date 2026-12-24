package symlink

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupSessionSymlinkCreatesLinkAndIsIdempotent(t *testing.T) {
	home := t.TempDir()
	agent := filepath.Join(t.TempDir(), "agent")
	t.Setenv("HOME", home)
	t.Setenv("PI_CODING_AGENT_DIR", agent)

	res := SetupSessionSymlink(true)
	if !res.Success {
		t.Fatalf("first setup = %+v", res)
	}
	link := filepath.Join(home, ".pi", "agent", "sessions")
	target, err := os.Readlink(link)
	if err != nil {
		t.Fatalf("readlink: %v", err)
	}
	wantTarget := filepath.Join(agent, "sessions")
	if target != wantTarget {
		t.Fatalf("target = %q want %q", target, wantTarget)
	}
	if st, err := os.Stat(wantTarget); err != nil || !st.IsDir() {
		t.Fatalf("omp sessions dir missing: %v", err)
	}

	again := SetupSessionSymlink(true)
	if !again.Success || !strings.Contains(again.Message, "Symlink already active") {
		t.Fatalf("idempotent setup = %+v", again)
	}
}

func TestSetupSessionSymlinkRefusesExistingRealDirectory(t *testing.T) {
	home := t.TempDir()
	agent := filepath.Join(t.TempDir(), "agent")
	t.Setenv("HOME", home)
	t.Setenv("PI_CODING_AGENT_DIR", agent)
	realDir := filepath.Join(home, ".pi", "agent", "sessions")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	res := SetupSessionSymlink(true)
	if res.Success || !strings.Contains(res.Message, "not pointing to") || !strings.Contains(res.Message, "Skipping overwrite") {
		t.Fatalf("real dir result = %+v", res)
	}
	if st, err := os.Stat(realDir); err != nil || !st.IsDir() {
		t.Fatal("existing real dir was replaced")
	}
}

func TestSetupSessionSymlinkRefusesForeignSymlink(t *testing.T) {
	home := t.TempDir()
	agent := filepath.Join(t.TempDir(), "agent")
	t.Setenv("HOME", home)
	t.Setenv("PI_CODING_AGENT_DIR", agent)
	link := filepath.Join(home, ".pi", "agent", "sessions")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.MkdirAll(elsewhere, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, link); err != nil {
		t.Fatal(err)
	}
	res := SetupSessionSymlink(true)
	if res.Success || !strings.Contains(res.Message, "not pointing to") {
		t.Fatalf("foreign symlink result = %+v", res)
	}
	if target, _ := os.Readlink(link); target != elsewhere {
		t.Fatalf("foreign symlink retargeted: %q", target)
	}
}

func TestSetupSessionSymlinkBrokenLinkFailsCleanly(t *testing.T) {
	home := t.TempDir()
	agent := filepath.Join(t.TempDir(), "agent")
	t.Setenv("HOME", home)
	t.Setenv("PI_CODING_AGENT_DIR", agent)
	link := filepath.Join(home, ".pi", "agent", "sessions")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "missing"), link); err != nil {
		t.Fatal(err)
	}
	res := SetupSessionSymlink(true)
	if res.Success || !strings.Contains(res.Message, "Failed to create session symlink") {
		t.Fatalf("broken symlink result = %+v", res)
	}
}
