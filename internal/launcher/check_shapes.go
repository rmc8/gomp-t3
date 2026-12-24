package launcher

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

type shapeOutcome struct {
	reason string
	done   bool
	cmd    *exec.Cmd
	waitCh chan error
}

type readyWatcher struct {
	mu      sync.Mutex
	buf     strings.Builder
	readyCh chan struct{}
	once    sync.Once
}

func (w *readyWatcher) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.buf.Write(p)
	text := w.buf.String()
	w.mu.Unlock()
	if strings.Contains(text, `"type":"ready"`) {
		w.once.Do(func() { close(w.readyCh) })
	}
	return len(p), nil
}

func runLaunchShape(exe string, args []string) shapeOutcome {
	cmd := exec.Command(exe, args...)
	cmd.Env = os.Environ()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return shapeOutcome{reason: err.Error(), done: true}
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return shapeOutcome{reason: err.Error(), done: true}
	}
	if err := cmd.Start(); err != nil {
		return shapeOutcome{reason: err.Error(), done: true}
	}
	watcher := &readyWatcher{readyCh: make(chan struct{})}
	go func() {
		_, _ = io.Copy(watcher, stdout)
	}()
	var stderrMu sync.Mutex
	var stderrBuf strings.Builder
	go func() {
		_, _ = io.Copy(&lockedWriter{mu: &stderrMu, w: &stderrBuf}, stderr)
	}()
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	timer := time.NewTimer(20 * time.Second)
	defer timer.Stop()
	select {
	case <-watcher.readyCh:
		return shapeOutcome{reason: "", cmd: cmd, waitCh: waitCh}
	case waitErr := <-waitCh:
		stderrMu.Lock()
		errText := stderrBuf.String()
		stderrMu.Unlock()
		if first := firstNonEmptyLine(errText); first != "" {
			return shapeOutcome{reason: sanitizeQuestion(first), done: true}
		}
		if waitErr != nil {
			if exitErr, ok := waitErr.(*exec.ExitError); ok {
				if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
					return shapeOutcome{reason: "exit signal " + signalName(ws.Signal()), done: true}
				}
				return shapeOutcome{reason: fmt.Sprintf("exit code %d", exitErr.ExitCode()), done: true}
			}
		}
		return shapeOutcome{reason: "exit code 0", done: true}
	case <-timer.C:
		return shapeOutcome{reason: "timed out", cmd: cmd, waitCh: waitCh}
	}
}

type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func firstNonEmptyLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		if t != "" {
			return t
		}
	}
	return ""
}

func stopShape(outcome shapeOutcome) {
	if outcome.done || outcome.cmd == nil || outcome.cmd.Process == nil {
		return
	}
	_ = outcome.cmd.Process.Signal(syscall.SIGTERM)
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	select {
	case <-outcome.waitCh: //nolint:errcheck // waiting for process exit
		return
	case <-timer.C:
		_ = outcome.cmd.Process.Kill()
		<-outcome.waitCh //nolint:errcheck // waiting for process exit
	}
}
