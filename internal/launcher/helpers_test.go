package launcher_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

var (
	buildOnce sync.Once
	builtBin  string
	buildErr  error
	buildDir  string
)

func TestMain(m *testing.M) {
	code := m.Run()
	if buildDir != "" {
		_ = os.RemoveAll(buildDir)
	}
	os.Exit(code)
}

func binaryPath(t *testing.T) string {
	t.Helper()
	buildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "gomp-t3-bin-")
		if err != nil {
			buildErr = err
			return
		}
		buildDir = dir
		bin := filepath.Join(dir, "gomp-t3")
		cmd := exec.Command("go", "build", "-o", bin, "../../cmd/gomp-t3")
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			buildErr = fmt.Errorf("go build: %v: %s", err, stderr.String())
		}
		builtBin = bin
	})
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	return builtBin
}

func baseEnvWith(overrides map[string]string) []string {
	drop := map[string]bool{
		"OMPT3_DELEGATE_TASKS":             true,
		"OMPT3_MAX_SUBAGENTS":              true,
		"OMPT3_SUBAGENT_ALLOWED_MODELS":    true,
		"OMPT3_SUBAGENT_DISALLOWED_MODELS": true,
		"OMP_PATH":                         true,
		"PI_CODING_AGENT_DIR":              true,
		"LAUNCH_LOG":                       true,
		"SCENARIO":                         true,
	}
	out := make([]string, 0, len(os.Environ())+len(overrides))
	for _, e := range os.Environ() {
		key := e
		if idx := strings.Index(e, "="); idx >= 0 {
			key = e[:idx]
		}
		if drop[key] {
			continue
		}
		out = append(out, e)
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func runBinary(t *testing.T, env map[string]string, args ...string) (string, string, int) {
	t.Helper()
	bin := binaryPath(t)
	cmd := exec.Command(bin, args...)
	cmd.Env = baseEnvWith(env)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("run binary: %v", err)
		}
	}
	return stdout.String(), stderr.String(), code
}

func toolsArg(args []string) (string, bool) {
	for i, a := range args {
		if a == "--tools" && i+1 < len(args) {
			return args[i+1], true
		}
		if strings.HasPrefix(a, "--tools=") {
			return strings.TrimPrefix(a, "--tools="), true
		}
	}
	return "", false
}

func hasArg(args []string, pred func(string) bool) bool {
	for _, a := range args {
		if pred(a) {
			return true
		}
	}
	return false
}
