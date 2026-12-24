package proxy

import (
	"encoding/json"
	"strings"

	"github.com/rmc8/gomp-t3/internal/frames"
)

func (P *Pipeline) handleDownstream(line string) {
	line, visible := visibleMessageLine(line)
	if !visible {
		return
	}
	trimmed := strings.TrimSpace(line)
	P.mu.Lock()
	defer P.mu.Unlock()
	if P.stopped {
		return
	}

	if !P.subagentSubscriptionSent && strings.Contains(trimmed, `"type":"ready"`) {
		P.subagentSubscriptionSent = true
		P.writeChild(`{"type":"set_subagent_subscription","level":"events"}` + "\n")
	}

	if frames.FrameHas(trimmed, "command", "set_subagent_subscription") {
		P.requestSubagentRefresh()
	}

	P.doctor.ObserveDownstream(trimmed)

	settleResult := P.settlement.HandleDownstreamFrame(trimmed)
	if settleResult.Handled {
		if !settleResult.Suppress && settleResult.Emit != "" {
			P.writeClient(settleResult.Emit)
			if strings.Contains(settleResult.Emit, `"agent_settled"`) {
				P.doctor.NoteSettled()
				P.holdOpen.Clear()
			}
		}
		return
	}

	cmdResult := P.commandBridge.HandleDownstreamFrame(trimmed)
	if cmdResult.Handled {
		if cmdResult.Emit != "" {
			P.writeClient(cmdResult.Emit)
		}
		return
	}

	if strings.Contains(trimmed, "ompt3-sub-") {
		var parsed map[string]any
		if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil && parsed != nil {
			handled, emit := P.subagents.HandleBridgeResponse(parsed)
			if handled {
				if emit != "" {
					P.writeClient(emit)
				}
				return
			}
		}
	}
	subResult := P.subagents.HandleDownstreamFrame(trimmed)
	if subResult.Handled {
		if subResult.Line != "" {
			P.writeClient(subResult.Line)
		}
		if subResult.TaskStarted || subResult.RefreshRequested {
			P.requestSubagentRefresh()
		}
		return
	}

	P.writeClient(line + "\n")
}

// Stop cancels pending refreshes and watchdog timers.
func (P *Pipeline) Stop() {
	P.mu.Lock()
	P.stopped = true
	P.mu.Unlock()
	P.commandBridge.Dispose()
	P.doctor.Stop()
}
