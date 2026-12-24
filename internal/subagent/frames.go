package subagent

import (
	"encoding/json"
	"strings"
)

// HandleDownstreamFrame handles one downstream frame from omp.
func (b *SubagentBridge) HandleDownstreamFrame(line string) DownstreamResult {
	if !strings.Contains(line, `"tool_execution_`) && !strings.Contains(line, `"subagent_`) {
		return DownstreamResult{}
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(line), &parsed); err != nil || parsed == nil {
		return DownstreamResult{}
	}
	typ, _ := parsed["type"].(string)
	if subagentEventTypes[typ] {
		return b.handleSubagentFrame(parsed)
	}
	isToolExecution := typ == "tool_execution_start" || typ == "tool_execution_update" || typ == "tool_execution_end"
	if !isToolExecution {
		return DownstreamResult{}
	}
	toolName, _ := parsed["toolName"].(string)
	invoked := toolName == "task"
	toolCallID, _ := parsed["toolCallId"].(string)

	if typ == "tool_execution_start" && toolCallID != "" {
		if invoked {
			isNew := !b.taskCalls[toolCallID]
			b.taskCalls[toolCallID] = true
			b.openCalls[toolCallID] = true
			if isNew {
				b.newTaskCallStarted = true
			}
		} else {
			b.nonTaskCalls[toolCallID] = true
		}
	}

	if !invoked {
		return DownstreamResult{}
	}

	if typ == "tool_execution_end" && toolCallID != "" {
		delete(b.subagentsByCall, toolCallID)
		delete(b.openCalls, toolCallID)
	}

	b.observeToolRecord(parsed["result"], toolCallID)
	b.observeToolRecord(parsed["partialResult"], toolCallID)
	taskStarted := b.newTaskCallStarted
	b.newTaskCallStarted = false
	conflict := b.reconciliationNeeded
	b.reconciliationNeeded = false
	ownerLines := b.TakePendingOwnerLines()
	return DownstreamResult{
		Handled:          true,
		Line:             line + "\n" + ownerLines,
		TaskStarted:      taskStarted,
		RefreshRequested: conflict,
	}
}

func (b *SubagentBridge) handleSubagentFrame(parsed map[string]any) DownstreamResult {
	payload, _ := parsed["payload"].(map[string]any)
	if payload == nil {
		payload = map[string]any{}
	}
	nested, _ := payload["progress"].(map[string]any)
	if nested == nil {
		nested = map[string]any{}
	}
	childID := ""
	if s, ok := stringValue(payload["id"]); ok && s != "" {
		childID = s
	} else if s, ok := stringValue(nested["id"]); ok && s != "" {
		childID = s
	}
	if childID == "" {
		return DownstreamResult{Handled: true}
	}

	ownIndex, hasOwnIndex := numberValue(payload["index"])
	if !hasOwnIndex {
		ownIndex, hasOwnIndex = numberValue(nested["index"])
	}
	observedStatus, hasObservedStatus := stringValue(payload["status"])
	if !hasObservedStatus {
		observedStatus, hasObservedStatus = stringValue(nested["status"])
	}
	typ, _ := parsed["type"].(string)
	var event map[string]any
	if typ == "subagent_event" {
		if e, ok := payload["event"].(map[string]any); ok {
			event = e
		}
	}
	if event == nil {
		event = map[string]any{}
	}

	explicit, _ := stringValue(payload["parentToolCallId"])
	callID := b.resolveCallID(explicit, childID)
	if callID != "" {
		b.adoptUnseenCall(callID)
	}
	if callID == "" {
		var obs observation
		if typ == "subagent_event" {
			done := event["type"] == "agent_end"
			obs = observation{live: !done, finished: done}
		} else {
			finished, stopReason, hasStopReason := terminalOutcome(observedStatus)
			obs = observation{
				status: observedStatus, hasStatus: hasObservedStatus,
				live: !finished, finished: finished,
				stopReason: stopReason, hasStopReason: hasStopReason,
			}
		}
		ownerLine := b.withholdChild(childID, obs)
		return DownstreamResult{Handled: true, Line: ownerLine, RefreshRequested: true}
	}

	calls := b.subagentsByCall[callID]
	if calls == nil {
		calls = map[string]*entry{}
		b.subagentsByCall[callID] = calls
	}
	ent := calls[childID]
	if ent == nil {
		ent = b.attachChild(calls, callID, childID, ownIndex, hasOwnIndex)
	}

	var name any
	if s, ok := stringValue(nested["agent"]); ok && s != "" {
		name = s
	} else if v, ok := payload["agent"]; ok {
		name = v
	}
	switch typ {
	case "subagent_lifecycle":
		b.mergeChildIdentity(ent, childID, name, map[string]any{})
		status, hasStatus := stringValue(payload["status"])
		b.applyStatus(ent, status, hasStatus)
	case "subagent_progress":
		b.mergeChildIdentity(ent, childID, name, nested)
		status, hasStatus := stringValue(nested["status"])
		b.applyStatus(ent, status, hasStatus)
	case "subagent_event":
		if message, ok := event["message"].(map[string]any); ok {
			if message["role"] == "assistant" {
				if content, ok := message["content"].([]any); ok {
					var sb strings.Builder
					for _, c := range content {
						cm, ok := c.(map[string]any)
						if !ok {
							continue
						}
						if cm["type"] == "text" {
							if t, ok := cm["text"].(string); ok {
								sb.WriteString(t)
							}
						}
					}
					if sb.Len() > 0 {
						ent._text = sb.String()
					}
				}
			}
		}
		if event["type"] == "agent_end" {
			ent.finished = true
		}
	}

	b.registerObserved(childID, callID, ent.step, ent.hasStep, observation{
		status: observedStatus, hasStatus: hasObservedStatus,
		live: !ent.finished, finished: ent.finished,
		stopReason: ent.stopReason, hasStopReason: ent.hasStopReason,
	})

	if !b.openCalls[callID] {
		return DownstreamResult{Handled: true}
	}
	return DownstreamResult{Handled: true, Line: b.synthesizeStatus(callID, calls)}
}
