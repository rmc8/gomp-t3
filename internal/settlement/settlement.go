package settlement

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/rmc8/gomp-t3/internal/frames"
	"github.com/rmc8/gomp-t3/internal/notices"
)

// Result is the outcome of inspecting one downstream frame.
type Result struct {
	Handled  bool
	Suppress bool
	Emit     string
}

// SettlementTracker tracks turn lifecycle state and harmonizes settlement
// between omp and T3 Code.
type SettlementTracker struct {
	LastPromptStatus string
	hasPromptStatus  bool

	pendingManualCompact      bool
	manualCompactSkipped      bool
	manualCompactAborted      bool
	manualCompactErrorMessage string

	bufferedCompactionStart *string

	cycleActive      bool
	sawCycleThisTurn bool
	settledThisCycle bool
	sawAbort         bool

	PendingSubagents func() int
	OnHoldOpen       func(notices.HoldOpenInfo)
	OnAbort          func()
}

func New() *SettlementTracker {
	return &SettlementTracker{}
}

func (t *SettlementTracker) lastStatusIsAborted() bool {
	return t.hasPromptStatus && t.LastPromptStatus == "aborted"
}

func (t *SettlementTracker) setLastStatus(status string) {
	t.LastPromptStatus = status
	t.hasPromptStatus = true
}

func (t *SettlementTracker) holdInfo() notices.HoldOpenInfo {
	count := 0
	if t.PendingSubagents != nil {
		count = t.PendingSubagents()
	}
	return notices.HoldOpenInfo{PendingSubagents: count, CountAuthoritative: count > 0}
}

// TickHoldOpen fires the hold-open observer when one is wired.
func (t *SettlementTracker) TickHoldOpen() {
	if t.OnHoldOpen != nil {
		t.OnHoldOpen(t.holdInfo())
	}
}

var (
	promptRe = regexp.MustCompile(`"type":\s*"prompt"`)
	abortRe  = regexp.MustCompile(`"type":\s*"abort(_and_prompt)?"`)
	renameRe = regexp.MustCompile(`"type":\s*"auto_compaction_(start|end)"`)
)

// HandleUpstreamFrame inspects upstream frames (T3 -> omp) to anticipate
// aborts or new prompts. It returns a synthesized downstream line, if any.
func (t *SettlementTracker) HandleUpstreamFrame(line string) string {
	if frames.FrameHas(line, "type", "compact") {
		t.pendingManualCompact = true
		t.manualCompactSkipped = false
		t.manualCompactAborted = false
		t.manualCompactErrorMessage = ""
		return `{"type":"compaction_start","reason":"user_requested","action":"manual"}` + "\n"
	}
	if promptRe.MatchString(line) {
		t.LastPromptStatus = ""
		t.hasPromptStatus = false
		t.sawCycleThisTurn = false
	} else if abortRe.MatchString(line) {
		t.setLastStatus("aborted")
		t.sawAbort = true
		t.bufferedCompactionStart = nil
		if t.OnAbort != nil {
			t.OnAbort()
		}
		if !t.cycleActive {
			t.settledThisCycle = true
			return `{"type":"agent_settled","aborted":true}` + "\n"
		}
	}
	return ""
}

func decodeObject(line string) (map[string]any, bool) {
	dec := json.NewDecoder(strings.NewReader(line))
	dec.UseNumber()
	var parsed any
	if err := dec.Decode(&parsed); err != nil {
		return nil, false
	}
	obj, ok := parsed.(map[string]any)
	return obj, ok
}

func numberOf(v any) (float64, bool) {
	switch n := v.(type) {
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case float64:
		return n, true
	case int64:
		return float64(n), true
	case int:
		return float64(n), true
	default:
		return 0, false
	}
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case json.Number:
		f, err := x.Float64()
		return err == nil && f != 0
	case float64:
		return x != 0
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	default:
		return true
	}
}
