package subagent

import (
	"encoding/json"
	"sort"
)

// AbortSweep terminalizes every tracked unfinished child and returns wire
// outputs for T3 and omp.
func (b *SubagentBridge) AbortSweep() (toClient []string, toOmp []string) {
	b.abortArmed = true
	b.preAbortCalls = map[string]bool{}
	for call := range b.taskCalls {
		b.preAbortCalls[call] = true
	}
	cancelled := map[string]bool{}
	callIDs := make([]string, 0, len(b.subagentsByCall))
	for callID := range b.subagentsByCall {
		callIDs = append(callIDs, callID)
	}
	sort.Strings(callIDs)
	for _, callID := range callIDs {
		calls := b.subagentsByCall[callID]
		childIDs := make([]string, 0, len(calls))
		for childID := range calls {
			childIDs = append(childIDs, childID)
		}
		sort.Strings(childIDs)
		for _, childID := range childIDs {
			ent := calls[childID]
			rec := b.childRegistry[childID]
			if rec != nil {
				rec.live = false
			}
			if ent.finished {
				continue
			}
			ent.finished = true
			if !ent.hasStopReason {
				ent.stopReason = "aborted"
				ent.hasStopReason = true
			}
			cancelled[childID] = true
			toOmp = append(toOmp, b.cancelLineFor(childID))
			if rec != nil {
				rec.finished = true
				rec.stopReason = ent.stopReason
				rec.hasStopReason = ent.hasStopReason
			}
		}
	}
	openIDs := make([]string, 0, len(b.openCalls))
	for callID := range b.openCalls {
		openIDs = append(openIDs, callID)
	}
	sort.Strings(openIDs)
	for _, callID := range openIDs {
		delete(b.openCalls, callID)
		calls := b.subagentsByCall[callID]
		if calls == nil {
			calls = map[string]*entry{}
		}
		payload := struct {
			Type       string `json:"type"`
			ToolCallID string `json:"toolCallId"`
			ToolName   string `json:"toolName"`
			Result     struct {
				Content []contentBlock `json:"content"`
			} `json:"result"`
		}{Type: "tool_execution_end", ToolCallID: callID, ToolName: "task"}
		payload.Result.Content = []contentBlock{{Type: "text", Text: b.statusLine(calls) + " · interrupted"}}
		data, _ := json.Marshal(payload)
		toClient = append(toClient, string(data)+"\n")
	}
	childIDs := make([]string, 0, len(b.childRegistry))
	for childID := range b.childRegistry {
		childIDs = append(childIDs, childID)
	}
	sort.Strings(childIDs)
	for _, childID := range childIDs {
		rec := b.childRegistry[childID]
		if !rec.live {
			continue
		}
		rec.live = false
		if cancelled[childID] {
			continue
		}
		rec.finished = true
		if !rec.hasStopReason {
			rec.stopReason = "aborted"
			rec.hasStopReason = true
		}
		toOmp = append(toOmp, b.cancelLineFor(childID))
	}
	return toClient, toOmp
}
