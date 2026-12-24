package launcher

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/rmc8/gomp-t3/internal/frames"
)

func probeTools(ompPath string, args []string) error {
	cmd := exec.Command(ompPath, args...)
	cmd.Env = setEnvVar(os.Environ(), "PI_CODING_AGENT_DIR", frames.OmpAgentDir())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if _, err := cmd.StdinPipe(); err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	var stderrMu sync.Mutex
	stderrBuf := ""
	stderrDone := make(chan struct{})
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := stderr.Read(buf)
			if n > 0 {
				stderrMu.Lock()
				stderrBuf += string(buf[:n])
				if len(stderrBuf) > 65536 {
					stderrBuf = stderrBuf[len(stderrBuf)-65536:]
				}
				stderrMu.Unlock()
			}
			if err != nil {
				close(stderrDone)
				return
			}
		}
	}()
	lines := make(chan string, 16)
	go func() {
		reader := bufio.NewReader(stdout)
		for {
			line, err := reader.ReadString('\n')
			if len(line) > 0 {
				lines <- strings.TrimRight(line, "\r\n")
			}
			if err != nil {
				close(lines)
				return
			}
		}
	}()

	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()

	killProbe := func() {
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigCh)
	done := make(chan struct{})
	defer close(done)
	var interrupted atomic.Bool
	go func() {
		select {
		case sig := <-sigCh:
			interrupted.Store(true)
			killProbe()
			signal.Reset(sig)
			signal.Stop(sigCh)
			_ = syscall.Kill(os.Getpid(), sig.(syscall.Signal))
			time.Sleep(time.Second)
			os.Exit(128 + int(sig.(syscall.Signal)))
		case <-done:
		}
	}()

	for {
		select {
		case line, ok := <-lines:
			if !ok {
				lines = nil
				continue
			}
			var parsed map[string]any
			if json.Unmarshal([]byte(line), &parsed) == nil && parsed["type"] == "ready" {
				timer.Stop()
				killProbe()
				<-waitCh //nolint:errcheck // waiting for process exit
				<-stderrDone
				return nil
			}
		case <-timer.C:
			killProbe()
			waitErr := <-waitCh
			_ = waitErr
			return errors.New("validation timed out before ready")
		case waitErr := <-waitCh:
			if interrupted.Load() {
				// The signal handler is re-raising the signal on this process.
				select {}
			}
			<-stderrDone
			stderrMu.Lock()
			captured := stderrBuf
			stderrMu.Unlock()
			if captured != "" {
				return errors.New(captured)
			}
			if waitErr != nil {
				if exitErr, ok := waitErr.(*exec.ExitError); ok {
					if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
						return fmt.Errorf("exited before ready (%s)", signalName(ws.Signal()))
					}
					return fmt.Errorf("exited before ready (exit code %d)", exitErr.ExitCode())
				}
				return fmt.Errorf("exited before ready (%s)", waitErr.Error())
			}
			return errors.New("exited before ready (exit code 0)")
		}
	}
}

func setEnvVar(base []string, key, value string) []string {
	out := make([]string, 0, len(base)+1)
	for _, entry := range base {
		k := entry
		if idx := strings.Index(entry, "="); idx >= 0 {
			k = entry[:idx]
		}
		if k == key {
			continue
		}
		out = append(out, entry)
	}
	return append(out, key+"="+value)
}

var signalNames = map[syscall.Signal]string{
	syscall.SIGABRT: "SIGABRT",
	syscall.SIGALRM: "SIGALRM",
	syscall.SIGFPE:  "SIGFPE",
	syscall.SIGHUP:  "SIGHUP",
	syscall.SIGILL:  "SIGILL",
	syscall.SIGINT:  "SIGINT",
	syscall.SIGKILL: "SIGKILL",
	syscall.SIGPIPE: "SIGPIPE",
	syscall.SIGQUIT: "SIGQUIT",
	syscall.SIGSEGV: "SIGSEGV",
	syscall.SIGTERM: "SIGTERM",
}

func signalName(sig syscall.Signal) string {
	if n, ok := signalNames[sig]; ok {
		return n
	}
	return sig.String()
}
