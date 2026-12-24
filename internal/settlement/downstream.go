package settlement

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/rmc8/gomp-t3/internal/frames"
)

// HandleDownstreamFrame inspects downstream frames (omp -> T3 Code) for
// settlement events.
func (t *SettlementTracker) HandleDownstreamFrame(line string) Result {
	if t.pendingManualCompact {
		if res := t.HandleManualCompactResponse(line); res.Handled {
			return res
		}
	}

	if strings.Contains(line, `"manual_compaction_start"`) || strings.Contains(line, `"manual_compaction_end"`) {
		parsed, ok := decodeObject(line)
		if ok {
			typ, _ := parsed["type"].(string)
			if typ == "manual_compaction_start" || typ == "manual_compaction_end" {
				if typ == "manual_compaction_end" && t.pendingManualCompact {
					t.manualCompactSkipped = parsed["skipped"] == true
					t.manualCompactAborted = parsed["aborted"] == true
					t.manualCompactErrorMessage = ""
					if e, ok := parsed["errorMessage"].(string); ok && e != "" {
						t.manualCompactErrorMessage = e
					}
				}
				return Result{Handled: true, Suppress: true}
			}
		}
	}

	if strings.Contains(line, `"agent_start"`) || strings.Contains(line, `"agent_end"`) {
		parsed, ok := decodeObject(line)
		if ok {
			typ, _ := parsed["type"].(string)
			if typ == "agent_start" {
				t.cycleActive = true
				t.sawCycleThisTurn = true
				t.settledThisCycle = false
				t.sawAbort = false
				t.bufferedCompactionStart = nil
				return Result{Handled: false}
			}
			if typ == "agent_end" && t.cycleActive {
				t.cycleActive = false
				if t.sawAbort {
					t.settledThisCycle = true
					return Result{
						Handled: true,
						Emit:    line + "\n" + `{"type":"agent_settled","aborted":true}` + "\n",
					}
				}
				return Result{Handled: false}
			}
		}
		return Result{Handled: false}
	}

	if frames.FrameHas(line, "agentInvoked", false) {
		if parsed, ok := decodeObject(line); ok {
			if typ, _ := parsed["type"].(string); typ == "response" {
				cmd, _ := parsed["command"].(string)
				success, _ := parsed["success"].(bool)
				data, _ := parsed["data"].(map[string]any)
				if cmd == "prompt" && success && data != nil {
					if invoked, ok := data["agentInvoked"].(bool); ok && !invoked {
						aborted := t.lastStatusIsAborted()
						settle := fmt.Sprintf(`{"type":"agent_settled","aborted":%t}`, aborted) + "\n"
						return Result{Handled: true, Emit: line + "\n" + settle}
					}
				}
			}
		}
	}

	if frames.FrameHas(line, "type", "prompt_result") {
		parsed, ok := decodeObject(line)
		status := ""
		agentInvoked := false
		var parsedSessionSettled any
		if ok {
			if s, present := parsed["status"]; present && truthy(s) {
				if ss, isStr := s.(string); isStr {
					status = ss
				} else {
					status = fmt.Sprint(s)
				}
				t.setLastStatus(status)
			}
			if v, isBool := parsed["agentInvoked"].(bool); isBool {
				agentInvoked = v
			}
			parsedSessionSettled = parsed["sessionSettled"]
		} else {
			if strings.Contains(line, `"aborted"`) {
				status = "aborted"
				t.setLastStatus(status)
			} else if strings.Contains(line, `"completed"`) {
				status = "completed"
				t.setLastStatus(status)
			}
		}
		sessionSettledFalse := false
		if b, isBool := parsedSessionSettled.(bool); isBool && !b {
			sessionSettledFalse = true
		}
		if agentInvoked && !t.settledThisCycle && !t.sawCycleThisTurn && !sessionSettledFalse {
			t.settledThisCycle = true
			t.cycleActive = false
			aborted := status == "aborted"
			return Result{
				Handled: true,
				Emit:    fmt.Sprintf(`{"type":"agent_settled","aborted":%t}`, aborted) + "\n",
			}
		}
		if agentInvoked && sessionSettledFalse {
			t.TickHoldOpen()
		}
		return Result{Handled: true, Suppress: true}
	}

	if frames.FrameHas(line, "type", "session_settled") {
		aborted := t.lastStatusIsAborted()
		return Result{
			Handled: true,
			Emit:    fmt.Sprintf(`{"type":"agent_settled","aborted":%t}`, aborted) + "\n",
		}
	}

	if frames.FrameHas(line, "command", "get_state") {
		if parsed, ok := decodeObject(line); ok {
			if typ, _ := parsed["type"].(string); typ == "response" {
				success, _ := parsed["success"].(bool)
				data, _ := parsed["data"].(map[string]any)
				if success && data != nil {
					queued, hasQueued := numberOf(data["queuedMessageCount"])
					_, hasPending := data["pendingMessageCount"]
					if hasQueued && !hasPending {
						pending := int64(queued)
						if pendingAsync, _ := data["hasPendingAsyncWork"].(bool); pendingAsync {
							pending++
						}
						data["pendingMessageCount"] = pending
						if pendingAsync, _ := data["hasPendingAsyncWork"].(bool); pendingAsync {
							t.TickHoldOpen()
						}
						b, _ := json.Marshal(parsed)
						return Result{Handled: true, Emit: string(b) + "\n"}
					}
				}
			}
		}
	}

	if frames.FrameHas(line, "type", "auto_compaction_start") {
		snapshot := line
		t.bufferedCompactionStart = &snapshot
		return Result{Handled: true, Suppress: true}
	}
	if frames.FrameHas(line, "type", "auto_compaction_end") {
		startLine := t.bufferedCompactionStart
		t.bufferedCompactionStart = nil
		if t.isSkippedCompaction(line) {
			return Result{Handled: true, Suppress: true}
		}
		endLine := t.translateCompactionEnd(line)
		if startLine == nil {
			return Result{Handled: true, Emit: endLine}
		}
		return Result{Handled: true, Emit: t.renameType(*startLine, "compaction_start") + endLine}
	}

	if frames.FrameHas(line, "type", "advisor_cost_changed") {
		return Result{Handled: true, Suppress: true}
	}

	return Result{}
}

// translateCompactionEnd maps an auto_compaction_end to a Pi compaction_end.
// Successful in-place methods (shake/spotlight) omit result; T3 treats any
// result-less compaction_end as a failure, so synthesize a result for that
// case while keeping aborts, skips and errorMessage intact.
func (t *SettlementTracker) translateCompactionEnd(line string) string {
	if parsed, ok := decodeObject(line); ok {
		if parsed["result"] == nil && !truthy(parsed["aborted"]) && !truthy(parsed["skipped"]) && !truthy(parsed["errorMessage"]) {
			parsed["result"] = map[string]any{"summary": "Context compacted."}
		}
		parsed["type"] = "compaction_end"
		data, _ := json.Marshal(parsed)
		return string(data) + "\n"
	}
	return t.renameType(line, "compaction_end")
}

func (t *SettlementTracker) isSkippedCompaction(line string) bool {
	if frames.FrameHas(line, "skipped", true) {
		return true
	}
	parsed, ok := decodeObject(line)
	if !ok {
		return false
	}
	skipped, _ := parsed["skipped"].(bool)
	return skipped
}

func (t *SettlementTracker) renameType(line, typ string) string {
	if parsed, ok := decodeObject(line); ok {
		parsed["type"] = typ
		b, _ := json.Marshal(parsed)
		return string(b) + "\n"
	}
	loc := renameRe.FindStringIndex(line)
	if loc == nil {
		return line + "\n"
	}
	replaced := line[:loc[0]] + `"type":"` + typ + `"` + line[loc[1]:]
	return replaced + "\n"
}
