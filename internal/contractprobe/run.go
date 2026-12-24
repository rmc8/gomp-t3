package contractprobe

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

type probeSession struct {
	timeoutMs int
	timeout   time.Duration
	deadline  time.Time
	launcher  string
	env       map[string]string
	results   []Result
	st        *state
	cmd       *exec.Cmd
	inW       *os.File
	spawnErr  error
}

// ProbeContract drives the launcher the way T3 Code does and checks each RPC
// promise the bridge makes to T3 Code. Makes no model call.
func ProbeContract(options Options) []Result {
	s := newProbeSession(options)
	s.start()
	s.runChecks()
	s.cleanup()
	return s.results
}

func newProbeSession(options Options) *probeSession {
	timeoutMs := options.TimeoutMs
	if timeoutMs <= 0 {
		timeoutMs = 30000
	}
	timeout := time.Duration(timeoutMs) * time.Millisecond
	launcher := options.LauncherPath
	if launcher == "" {
		if exe, err := os.Executable(); err == nil {
			launcher = exe
		} else {
			launcher = os.Args[0]
		}
	}
	return &probeSession{
		timeoutMs: timeoutMs,
		timeout:   timeout,
		deadline:  time.Now().Add(timeout),
		launcher:  launcher,
		env:       options.Env,
		st:        newState(),
	}
}

func (s *probeSession) record(index int, ok bool, detail string) {
	s.results = append(s.results, Result{Name: CheckNames[index], OK: ok, Detail: detail})
}

func (s *probeSession) start() {
	inR, inW, err := os.Pipe()
	if err != nil {
		s.spawnErr = err
		s.st.spawnErr = err
		return
	}
	outR, outW, err1 := os.Pipe()
	errR, errW, err2 := os.Pipe()
	if err1 != nil || err2 != nil {
		s.spawnErr = errors.New("cannot create pipes")
		s.st.spawnErr = s.spawnErr
		_ = inR.Close()
		_ = inW.Close()
		if outR != nil {
			_ = outR.Close()
		}
		if outW != nil {
			_ = outW.Close()
		}
		if errR != nil {
			_ = errR.Close()
		}
		if errW != nil {
			_ = errW.Close()
		}
		return
	}

	cmd := exec.Command(s.launcher, "--mode", "rpc", "--no-session")
	cmd.Stdin = inR
	cmd.Stdout = outW
	cmd.Stderr = errW
	env := os.Environ()
	for k, v := range s.env {
		env = append(env, k+"="+v)
	}
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		s.spawnErr = err
	}
	s.cmd = cmd
	s.inW = inW
	_ = inR.Close()
	_ = outW.Close()
	_ = errW.Close()
	if s.spawnErr != nil {
		s.st.spawnErr = s.spawnErr
		_ = outR.Close()
		_ = errR.Close()
		_ = inW.Close()
		return
	}

	var readers sync.WaitGroup
	readers.Add(2)
	go func() {
		defer readers.Done()
		defer func() { _ = outR.Close() }()
		reader := bufio.NewReader(outR)
		for {
			line, err := reader.ReadString('\n')
			if len(line) > 0 {
				s.st.addLine(line)
			}
			if err != nil {
				s.st.mu.Lock()
				s.st.stdoutDone = true
				s.st.broadcastLocked()
				s.st.mu.Unlock()
				return
			}
		}
	}()
	go func() {
		defer readers.Done()
		defer func() { _ = errR.Close() }()
		buf := make([]byte, 4096)
		for {
			n, err := errR.Read(buf)
			if n > 0 {
				s.st.mu.Lock()
				s.st.stderr += string(buf[:n])
				if len(s.st.stderr) > 2000 {
					s.st.stderr = s.st.stderr[len(s.st.stderr)-2000:]
				}
				s.st.broadcastLocked()
				s.st.mu.Unlock()
			}
			if err != nil {
				s.st.mu.Lock()
				s.st.stderrDone = true
				s.st.broadcastLocked()
				s.st.mu.Unlock()
				return
			}
		}
	}()
	go func() {
		waitErr := cmd.Wait()
		readers.Wait()
		info := exitInfo{}
		if waitErr == nil {
			info.code = 0
		} else if exitErr, ok := waitErr.(*exec.ExitError); ok {
			if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
				info.signal = signalName(ws.Signal())
			} else {
				info.code = exitErr.ExitCode()
			}
		} else {
			info.code = 1
		}
		s.st.mu.Lock()
		s.st.exit = &info
		s.st.broadcastLocked()
		s.st.mu.Unlock()
		close(s.st.exitCh)
	}()
}

func (s *probeSession) waitFailureBase(outcome waitOutcome) string {
	s.st.mu.Lock()
	spawnErrNow := s.st.spawnErr
	exitNow := s.st.exit
	s.st.mu.Unlock()
	if spawnErrNow != nil {
		return spawnErrNow.Error()
	}
	if outcome.reason == "closed" && exitNow != nil {
		return describeExit(*exitNow)
	}
	ms := outcome.ms
	if ms <= 0 {
		ms = s.timeoutMs
	}
	return fmt.Sprintf("timed out after %d ms", ms)
}

func (s *probeSession) fail(index int, base string) {
	first := s.st.firstStderr()
	if first != "" {
		s.record(index, false, fmt.Sprintf("%s (stderr: %s)", base, cleanDetail(first)))
	} else {
		s.record(index, false, base)
	}
}

func (s *probeSession) sendRequest(id, typ string) {
	if s.inW == nil {
		return
	}
	payload := struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	}{ID: id, Type: typ}
	data, _ := json.Marshal(payload)
	_, _ = s.inW.Write(append(data, '\n'))
}

func (s *probeSession) applyExit(index int, info exitInfo) {
	base := describeExit(info)
	if info.code == 0 && info.signal == "" {
		s.record(index, true, base)
	} else {
		s.fail(index, base)
	}
}

func (s *probeSession) cleanup() {
	if s.cmd != nil && s.spawnErr == nil {
		s.st.mu.Lock()
		exited := s.st.exit != nil
		s.st.mu.Unlock()
		if !exited {
			if s.inW != nil {
				_ = s.inW.Close()
			}
			if s.cmd.Process != nil {
				_ = s.cmd.Process.Signal(syscall.SIGTERM)
			}
			timer := time.NewTimer(3 * time.Second)
			select {
			case <-s.st.exitCh:
				timer.Stop()
			case <-timer.C:
				if s.cmd.Process != nil {
					_ = s.cmd.Process.Kill()
				}
				select {
				case <-s.st.exitCh:
				case <-time.After(2 * time.Second):
				}
			}
		}
	} else if s.inW != nil {
		_ = s.inW.Close()
	}
}
