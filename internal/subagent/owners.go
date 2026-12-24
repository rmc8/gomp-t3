package subagent

import (
	"encoding/json"
	"fmt"
	"strings"
)

func (b *SubagentBridge) TakePendingOwnerLines() string {
	if len(b.pendingOwnerLines) == 0 {
		return ""
	}
	out := strings.Join(b.pendingOwnerLines, "")
	b.pendingOwnerLines = b.pendingOwnerLines[:0]
	return out
}

func (b *SubagentBridge) ProjectTerminalToOwner(rec *childRec, childID string, obs observation) string {
	if rec == nil || rec.ownerCallID == "" || !obs.finished {
		return ""
	}
	if !b.openCalls[rec.ownerCallID] {
		return ""
	}
	calls := b.subagentsByCall[rec.ownerCallID]
	if calls == nil {
		return ""
	}
	entry := calls[childID]
	if entry == nil || entry.finished {
		return ""
	}
	entry.finished = true
	if obs.hasStopReason {
		entry.stopReason = obs.stopReason
		entry.hasStopReason = true
	}
	return b.synthesizeStatus(rec.ownerCallID, calls)
}

func (b *SubagentBridge) withholdChild(childID string, obs observation) string {
	rec := b.registerObserved(childID, "", 0, false, obs)
	return b.ProjectTerminalToOwner(rec, childID, obs)
}

func (b *SubagentBridge) cancelLineFor(childID string) string {
	b.seq++
	id := fmt.Sprintf("ompt3-sub-%d", b.seq)
	payload := struct {
		ID         string `json:"id"`
		Type       string `json:"type"`
		SubagentID string `json:"subagentId"`
	}{ID: id, Type: "cancel_subagent", SubagentID: childID}
	data, _ := json.Marshal(payload)
	return string(data) + "\n"
}
