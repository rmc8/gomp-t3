package subagent

import (
	"encoding/json"
	"time"
)

var subagentEventTypes = map[string]bool{
	"subagent_lifecycle": true,
	"subagent_progress":  true,
	"subagent_event":     true,
}

type entry struct {
	agent         string
	model         string
	step          float64
	hasStep       bool
	finished      bool
	stopReason    string
	hasStopReason bool
	_intent       string
	_text         string
	_lastNarr     string
}

type childRec struct {
	ownerCallID   string
	step          float64
	hasStep       bool
	live          bool
	status        string
	hasStatus     bool
	finished      bool
	stopReason    string
	hasStopReason bool
}

type observation struct {
	status        string
	hasStatus     bool
	live          bool
	finished      bool
	stopReason    string
	hasStopReason bool
}

// DownstreamResult is the outcome of inspecting one frame.
type DownstreamResult struct {
	Handled          bool
	Line             string
	TaskStarted      bool
	RefreshRequested bool
}

// SubagentBridge tracks omp's task subagents and renders them as plain tool
// cards with compact live status lines.
type SubagentBridge struct {
	subagentsByCall map[string]map[string]*entry
	taskCalls       map[string]bool
	openCalls       map[string]bool
	childRegistry   map[string]*childRec
	nonTaskCalls    map[string]bool
	adoptedCalls    map[string]bool

	abortArmed    bool
	preAbortCalls map[string]bool
	OnOmpLine     func(string)

	seq                int
	refreshPending     bool
	refreshRequestedAt time.Time
	refreshStale       time.Duration
	lastRefreshAt      time.Time
	refreshMinInterval time.Duration

	newTaskCallStarted   bool
	reconciliationNeeded bool
	pendingOwnerLines    []string
}

func New() *SubagentBridge {
	return &SubagentBridge{
		subagentsByCall:    map[string]map[string]*entry{},
		taskCalls:          map[string]bool{},
		openCalls:          map[string]bool{},
		childRegistry:      map[string]*childRec{},
		nonTaskCalls:       map[string]bool{},
		adoptedCalls:       map[string]bool{},
		refreshStale:       10 * time.Second,
		refreshMinInterval: time.Second,
	}
}

func terminalOutcome(status string) (finished bool, stopReason string, hasStopReason bool) {
	switch status {
	case "completed", "done", "success":
		return true, "", false
	case "aborted":
		return true, "aborted", true
	case "failed", "error":
		return true, "error", true
	}
	return false, "", false
}

func numberValue(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

func stringValue(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}

// DisarmAbort disarms the post-abort cancellation window.
func (b *SubagentBridge) DisarmAbort() {
	b.abortArmed = false
	b.preAbortCalls = nil
}
