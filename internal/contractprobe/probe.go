package contractprobe

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	FrameLimitBytes = 1024 * 1024
)

// CommandSources is Pi's source enum for slash commands.
var CommandSources = []string{"extension", "prompt", "skill"}

// CheckNames are the eight contract promises reported in order.
var CheckNames = []string{
	"ready frame",
	"subagent subscription accepted",
	"get_commands answer",
	"get_state answer",
	"get_available_models answer",
	"get_session_stats answer",
	"get_last_assistant_text answer",
	"shutdown on stdin EOF",
}

const (
	probeCommandsID     = "ompt3-probe-1"
	probeStateID        = "ompt3-probe-2"
	probeModelsID       = "ompt3-probe-3"
	probeSessionStatsID = "ompt3-probe-4"
	probeLastTextID     = "ompt3-probe-5"
)

// Result is one contract check outcome.
type Result struct {
	Name   string
	OK     bool
	Detail string
}

// Options configures ProbeContract.
type Options struct {
	// LauncherPath is the executable invoked with --mode rpc --no-session.
	// Empty defaults to the current executable.
	LauncherPath string
	TimeoutMs    int
	Env          map[string]string
}

var controlRe = regexp.MustCompile(`[\x00-\x1f\x7f]`)

func cleanDetail(text string) string {
	return strings.TrimSpace(controlRe.ReplaceAllString(text, " "))
}

type exitInfo struct {
	code   int
	signal string
}

func describeExit(info exitInfo) string {
	if info.signal != "" {
		return "exit signal " + info.signal
	}
	return fmt.Sprintf("exit code %d", info.code)
}

func signalName(sig os.Signal) string {
	switch sig {
	case syscall.SIGABRT:
		return "SIGABRT"
	case syscall.SIGALRM:
		return "SIGALRM"
	case syscall.SIGFPE:
		return "SIGFPE"
	case syscall.SIGHUP:
		return "SIGHUP"
	case syscall.SIGILL:
		return "SIGILL"
	case syscall.SIGINT:
		return "SIGINT"
	case syscall.SIGKILL:
		return "SIGKILL"
	case syscall.SIGPIPE:
		return "SIGPIPE"
	case syscall.SIGQUIT:
		return "SIGQUIT"
	case syscall.SIGSEGV:
		return "SIGSEGV"
	case syscall.SIGTERM:
		return "SIGTERM"
	}
	if sig == nil {
		return ""
	}
	return sig.String()
}

type frameEntry struct {
	frame map[string]any
	line  string
}

type state struct {
	mu         sync.Mutex
	frames     []frameEntry
	changed    chan struct{}
	exit       *exitInfo
	exitCh     chan struct{}
	spawnErr   error
	stderr     string
	stdoutDone bool
	stderrDone bool
}

func newState() *state {
	return &state{changed: make(chan struct{}), exitCh: make(chan struct{})}
}

func (s *state) broadcastLocked() {
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *state) addLine(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	var obj any
	dec := json.NewDecoder(strings.NewReader(line))
	dec.UseNumber()
	if err := dec.Decode(&obj); err != nil {
		return
	}
	frame, ok := obj.(map[string]any)
	if !ok {
		return
	}
	s.mu.Lock()
	s.frames = append(s.frames, frameEntry{frame: frame, line: line})
	s.broadcastLocked()
	s.mu.Unlock()
}

type waitOutcome struct {
	entry  *frameEntry
	reason string // "timeout" or "closed"
	ms     int
}

func (s *state) waitFor(pred func(map[string]any) bool, timeout time.Duration, deadline time.Time) waitOutcome {
	for {
		s.mu.Lock()
		for i, entry := range s.frames {
			if pred(entry.frame) {
				s.frames = append(s.frames[:i], s.frames[i+1:]...)
				s.mu.Unlock()
				return waitOutcome{entry: &entry}
			}
		}
		if s.spawnErr != nil || s.exit != nil {
			s.mu.Unlock()
			return waitOutcome{reason: "closed"}
		}
		bound := time.Until(deadline)
		if timeout < bound {
			bound = timeout
		}
		if bound <= 0 {
			s.mu.Unlock()
			return waitOutcome{reason: "timeout", ms: 0}
		}
		ch := s.changed
		s.mu.Unlock()
		timer := time.NewTimer(bound)
		select {
		case <-ch:
			timer.Stop()
		case <-timer.C:
			s.mu.Lock()
			// Re-check once to avoid racing a signal and timer.
			for i, entry := range s.frames {
				if pred(entry.frame) {
					s.frames = append(s.frames[:i], s.frames[i+1:]...)
					s.mu.Unlock()
					return waitOutcome{entry: &entry}
				}
			}
			s.mu.Unlock()
			return waitOutcome{reason: "timeout", ms: int(bound / time.Millisecond)}
		}
	}
}

func (s *state) firstStderr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, line := range strings.Split(s.stderr, "\n") {
		t := strings.TrimSpace(line)
		if t != "" {
			return t
		}
	}
	return ""
}

// ProbeContract drives the launcher the way T3 Code does and checks each RPC
// promise the bridge makes to T3 Code. Makes no model call.
