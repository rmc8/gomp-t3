package launcher_test

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const fakeOmpScript = `#!/bin/sh
if [ "$1" = "--version" ]; then echo "omp/18.12.6"; exit 0; fi
if [ "$1" = "models" ]; then
  echo '{"models":[{"provider":"zai","id":"glm-5.3-flash","name":"GLM 5.3 Flash","contextWindow":100,"thinking":["low","high"]},{"provider":"anthropic","id":"claude-x","name":"Claude X","maxTokens":4096}]}'
  exit 0
fi
if [ -n "$LAUNCH_LOG" ]; then
  line=""
  for a in "$@"; do
    b=$(printf '%s' "$a" | base64 | tr -d '\n')
    line="$line $b"
  done
  printf '%s\n' "$line" >> "$LAUNCH_LOG"
  printf '%s\n' "$PI_CODING_AGENT_DIR" >> "$LAUNCH_LOG.agentdir"
  printf '%s\n' "$$" >> "$LAUNCH_LOG.pids"
fi
tools=""
want=0
for a in "$@"; do
  if [ "$want" = "1" ]; then tools="$a"; want=0; continue; fi
  case "$a" in
    --tools) want=1;;
    --tools=*) tools="${a#--tools=}";;
  esac
done
bad=""
if [ "$SCENARIO" = "all" ]; then
  bad="$tools"
else
  oldifs="$IFS"
  IFS=","
  for t in $tools; do
    if [ "$t" = "missing" ]; then
      bad="${bad:+$bad,}$t"
    elif [ "$t" = "lsp" ]; then
      case "$SCENARIO" in
        single|slow|late-rejection|plural) bad="${bad:+$bad,}$t";;
      esac
    elif [ "$t" = "find" ] && [ "$SCENARIO" = "plural" ]; then
      bad="${bad:+$bad,}$t"
    fi
  done
  IFS="$oldifs"
fi
if [ -n "$bad" ]; then
  if [ "$SCENARIO" = "late-rejection" ]; then sleep 1.1; fi
  case "$bad" in
    *,*) echo "Error: Unknown tools in --tools: $bad." >&2;;
    *) echo "Error: Unknown tool in --tools: $bad." >&2;;
  esac
  exit 2
fi
if [ "$SCENARIO" = "failure" ]; then echo "Unrelated startup failure" >&2; exit 2; fi
if [ "$SCENARIO" = "early-exit" ]; then exit 0; fi
if [ "$SCENARIO" = "interrupt" ]; then
  while true; do sleep 1; done
fi
if [ "$SCENARIO" = "slow" ]; then sleep 1.1; fi
echo '{"type":"ready","protocolVersion":1}'
printf '%s\n' '{"type":"available_commands_update","commands":[{"name":"context","description":"Show context usage","source":"builtin"}]}'
while IFS= read -r line || [ -n "$line" ]; do
  case "$line" in
    *set_subagent_subscription*) printf '%s\n' '{"type":"response","command":"set_subagent_subscription","success":true}';;
    *get_state*) printf '%s\n' '{"type":"response","id":"ompt3-probe-2","success":true,"data":{"isStreaming":false,"isCompacting":false,"queuedMessageCount":0,"pendingMessageCount":0}}';;
    *get_available_commands*) printf '%s\n' '{"id":"ompt3-cmds-1","type":"response","success":true,"data":{"commands":[{"name":"stats","description":"Stats","source":"builtin"}]}}';;
    *get_commands*) printf '%s\n' '{"type":"response","id":"ompt3-probe-1","success":true,"data":{"commands":[{"name":"context","description":"Show context usage","source":"builtin"}]}}';;
    *ompt3-probe-4*) printf '%s\n' '{"type":"response","id":"ompt3-probe-4","success":true,"data":{"tokens":{"total":0}}}';;
    *ompt3-probe-5*) printf '%s\n' '{"type":"response","id":"ompt3-probe-5","success":true,"data":{}}';;
  esac
done
`

func writeFakeOmp(t *testing.T, script string, mode os.FileMode) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "omp")
	if err := os.WriteFile(file, []byte(script), mode); err != nil {
		t.Fatal(err)
	}
	return file
}

type launchResult struct {
	stdout     string
	stderr     string
	launches   [][]string
	agentDirs  []string
	pids       []int
	exitCode   int
	signaled   bool
	waitedOkay bool
}

func parseLaunchLog(t *testing.T, logPath string) (launches [][]string, agentDirs []string, pids []int) {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if err == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			fields := strings.Fields(line)
			args := make([]string, 0, len(fields))
			for _, f := range fields {
				decoded, derr := base64.StdEncoding.DecodeString(f)
				if derr != nil {
					t.Fatalf("base64 arg %q: %v", f, derr)
				}
				args = append(args, string(decoded))
			}
			launches = append(launches, args)
		}
	}
	if data, err := os.ReadFile(logPath + ".agentdir"); err == nil {
		for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
			if line != "" || strings.Contains(string(data), "\n") {
				agentDirs = append(agentDirs, line)
			}
		}
	}
	if data, err := os.ReadFile(logPath + ".pids"); err == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			var pid int
			if _, err := fmt.Sscanf(line, "%d", &pid); err == nil && pid > 0 {
				pids = append(pids, pid)
			}
		}
	}
	return launches, agentDirs, pids
}

func runLauncher(t *testing.T, scenario string, args []string, env map[string]string) launchResult {
	t.Helper()
	bin := binaryPath(t)
	dir := t.TempDir()
	fake := writeFakeOmp(t, fakeOmpScript, 0o755)
	logPath := filepath.Join(dir, "launches.log")
	overrides := map[string]string{
		"OMP_PATH":             fake,
		"OMPT3_DELEGATE_TASKS": "1",
		"OMPT3_MAX_SUBAGENTS":  "",
		"SCENARIO":             scenario,
		"LAUNCH_LOG":           logPath,
		"HOME":                 dir,
		"XDG_CACHE_HOME":       filepath.Join(dir, "cache"),
		"XDG_STATE_HOME":       filepath.Join(dir, "state"),
		"XDG_CONFIG_HOME":      filepath.Join(dir, "config"),
		"PI_CODING_AGENT_DIR":  filepath.Join(dir, "agent"),
	}
	for k, v := range env {
		if v == "\x00unset" {
			delete(overrides, k)
			continue
		}
		overrides[k] = v
	}
	cmd := exec.Command(bin, append([]string{"--mode", "rpc"}, args...)...)
	cmd.Env = baseEnvWith(overrides)
	var stdout, stderr lockedBuffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start launcher: %v", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	var waitErr error
	if scenario == "interrupt" {
		time.Sleep(500 * time.Millisecond)
		_ = cmd.Process.Signal(syscall.SIGTERM)
		waitErr = <-exited
	} else {
		deadline := time.After(7 * time.Second)
		ready := make(chan struct{})
		go func() {
			for {
				if strings.Contains(stdout.String(), `"type":"ready"`) {
					select {
					case <-ready:
					default:
						close(ready)
					}
					return
				}
				select {
				case err := <-exited:
					exited <- err
					return
				case <-time.After(2 * time.Millisecond):
				}
			}
		}()
		select {
		case <-ready:
			_ = cmd.Process.Signal(syscall.SIGTERM)
			select {
			case waitErr = <-exited:
			case <-time.After(5 * time.Second):
				_ = cmd.Process.Kill()
				waitErr = <-exited
			}
		case waitErr = <-exited:
		case <-deadline:
			_ = cmd.Process.Kill()
			waitErr = <-exited
		}
	}
	result := launchResult{stdout: stdout.String(), stderr: stderr.String()}
	result.launches, result.agentDirs, result.pids = parseLaunchLog(t, logPath)
	if waitErr != nil {
		if exitErr, ok := waitErr.(*exec.ExitError); ok {
			if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
				result.signaled = true
			}
			result.exitCode = exitErr.ExitCode()
		} else {
			t.Fatalf("wait launcher: %v", waitErr)
		}
	}
	result.waitedOkay = true
	return result
}
