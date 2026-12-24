package notices

import (
	"encoding/json"
	"sync/atomic"
)

// NoticeCounter is shared process-wide so notify ids stay unique.
var NoticeCounter atomic.Int64

// NotifyFrame builds one notify frame. id is diagnostic only but unique per
// process.
func NotifyFrame(counter int64, message string) string {
	payload := struct {
		Type       string `json:"type"`
		ID         string `json:"id"`
		Method     string `json:"method"`
		Message    string `json:"message"`
		NotifyType string `json:"notifyType"`
	}{
		Type:       "extension_ui_request",
		ID:         "ompt3-notice-" + itoa(counter),
		Method:     "notify",
		Message:    message,
		NotifyType: "info",
	}
	b, _ := json.Marshal(payload)
	return string(b) + "\n"
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// HoldOpenInfo describes why a run is being held open.
type HoldOpenInfo struct {
	PendingSubagents   int
	CountAuthoritative bool
}

// HoldOpenText is the in-thread hold-open notice text.
func HoldOpenText(info *HoldOpenInfo) string {
	if info != nil && info.CountAuthoritative && info.PendingSubagents > 0 {
		if info.PendingSubagents == 1 {
			return "Run held open: 1 pending subagent"
		}
		return "Run held open: " + itoa(int64(info.PendingSubagents)) + " pending subagents"
	}
	return "Run held open: pending background work"
}

// HoldOpenTracker emits at most one hold-open notice per hold interval,
// re-emitting only when the pending signature changes.
type HoldOpenTracker struct {
	emit          func(string)
	counter       int64
	lastSignature *string
}

func NewHoldOpenTracker(emit func(string)) *HoldOpenTracker {
	return &HoldOpenTracker{emit: emit}
}

func (t *HoldOpenTracker) Tick(info *HoldOpenInfo) bool {
	signature := "background"
	if info != nil && info.CountAuthoritative && info.PendingSubagents > 0 {
		signature = "subagents:" + itoa(int64(info.PendingSubagents))
	}
	if t.lastSignature != nil && *t.lastSignature == signature {
		return false
	}
	s := signature
	t.lastSignature = &s
	t.counter++
	if t.emit != nil {
		t.emit(NotifyFrame(t.counter, HoldOpenText(info)))
	}
	return true
}

// Clear resets hold state when the run settles; the next hold emits again.
func (t *HoldOpenTracker) Clear() {
	t.lastSignature = nil
}
