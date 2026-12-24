package subagent

import (
	"sort"
	"strings"
)

// HandleBridgeResponse handles responses to bridge-injected subagent RPC.
func (b *SubagentBridge) HandleBridgeResponse(parsed map[string]any) (bool, string) {
	if parsed == nil {
		return false, ""
	}
	if parsed["type"] != "response" {
		return false, ""
	}
	id, ok := parsed["id"].(string)
	if !ok || !strings.HasPrefix(id, "ompt3-sub-") {
		return false, ""
	}
	if parsed["command"] == "get_subagents" {
		b.refreshPending = false
		if parsed["success"] == true {
			if data, ok := parsed["data"].(map[string]any); ok {
				if subs, ok := data["subagents"].([]any); ok {
					return true, b.mergeSnapshots(subs)
				}
			}
		}
		return true, ""
	}
	return true, ""
}

func (b *SubagentBridge) mergeSnapshots(subagents []any) string {
	changedCalls := map[string]map[string]*entry{}
	var ownerOut strings.Builder
	for _, raw := range subagents {
		snap, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		childID, _ := snap["id"].(string)
		if childID == "" {
			continue
		}
		snapStatus, hasSnapStatus := stringValue(snap["status"])
		explicit, _ := snap["parentToolCallId"].(string)
		callID := b.resolveCallID(explicit, childID)
		if callID != "" {
			b.adoptUnseenCall(callID)
		}
		if callID == "" {
			finished, stopReason, hasStopReason := terminalOutcome(snapStatus)
			obs := observation{
				status: snapStatus, hasStatus: hasSnapStatus,
				live: !finished, finished: finished,
				stopReason: stopReason, hasStopReason: hasStopReason,
			}
			if line := b.withholdChild(childID, obs); line != "" {
				ownerOut.WriteString(line)
			}
			continue
		}
		calls := b.subagentsByCall[callID]
		if calls == nil {
			calls = map[string]*entry{}
			b.subagentsByCall[callID] = calls
		}
		_, existed := calls[childID]
		index, hasIndex := numberValue(snap["index"])
		ent := calls[childID]
		if ent == nil {
			ent = b.attachChild(calls, callID, childID, index, hasIndex)
		}
		if !existed {
			changedCalls[callID] = calls
		}
		if b.applySnapshot(ent, snap, childID) {
			changedCalls[callID] = calls
		}
		b.registerObserved(childID, callID, ent.step, ent.hasStep, observation{
			status: snapStatus, hasStatus: hasSnapStatus,
			live: !ent.finished, finished: ent.finished,
			stopReason: ent.stopReason, hasStopReason: ent.hasStopReason,
		})
	}
	var out strings.Builder
	callIDs := make([]string, 0, len(changedCalls))
	for callID := range changedCalls {
		callIDs = append(callIDs, callID)
	}
	sort.Strings(callIDs)
	for _, callID := range callIDs {
		if b.openCalls[callID] {
			out.WriteString(b.synthesizeStatus(callID, changedCalls[callID]))
		}
	}
	out.WriteString(ownerOut.String())
	return out.String()
}

func (b *SubagentBridge) applySnapshot(ent *entry, snap map[string]any, childID string) bool {
	changed := false
	name := childID
	if s, ok := stringValue(snap["agent"]); ok && s != "" {
		name = s
	}
	progress, _ := snap["progress"].(map[string]any)
	if progress == nil {
		progress = map[string]any{}
	}
	if b.mergeChildIdentity(ent, childID, name, progress) {
		changed = true
	}
	status, hasStatus := stringValue(snap["status"])
	b.applyStatus(ent, status, hasStatus)
	narration := ent._intent
	if narration == "" {
		narration = ent._text
	}
	if narration != "" && narration != ent._lastNarr {
		ent._lastNarr = narration
		changed = true
	}
	return changed
}
