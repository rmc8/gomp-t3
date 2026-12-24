package subagent

import (
	"encoding/json"
	"fmt"
	"time"
)

func (b *SubagentBridge) registerObserved(childID, ownerCallID string, step float64, hasStep bool, obs observation) *childRec {
	rec := b.childRegistry[childID]
	if rec == nil {
		rec = &childRec{live: true}
		b.childRegistry[childID] = rec
	}
	if ownerCallID != "" && rec.ownerCallID == "" {
		rec.ownerCallID = ownerCallID
		rec.step = step
		rec.hasStep = hasStep
	}
	if obs.hasStatus {
		rec.status = obs.status
		rec.hasStatus = true
	}
	if obs.finished {
		rec.finished = true
		if obs.hasStopReason {
			rec.stopReason = obs.stopReason
			rec.hasStopReason = true
		}
	}
	if rec.finished {
		rec.live = false
	} else {
		rec.live = obs.live
	}
	if b.abortArmed && rec.live && rec.ownerCallID != "" && b.preAbortCalls != nil && b.preAbortCalls[rec.ownerCallID] {
		rec.live = false
		rec.finished = true
		if !rec.hasStopReason {
			rec.stopReason = "aborted"
			rec.hasStopReason = true
		}
		if b.OnOmpLine != nil {
			b.OnOmpLine(b.cancelLineFor(childID))
		}
	}
	return rec
}

func (b *SubagentBridge) adoptUnseenCall(callID string) {
	if b.taskCalls[callID] {
		return
	}
	b.taskCalls[callID] = true
	b.adoptedCalls[callID] = true
}

func (b *SubagentBridge) attachChild(calls map[string]*entry, callID, childID string, ownIndex float64, hasOwnIndex bool) *entry {
	rec := b.childRegistry[childID]
	var frozenStep float64
	hasFrozen := false
	if rec != nil && rec.ownerCallID == callID && rec.hasStep {
		frozenStep = rec.step
		hasFrozen = true
	}
	step := b.assignStep(calls, ownIndex, hasOwnIndex)
	if hasFrozen {
		step = frozenStep
	}
	ent := &entry{step: step, hasStep: true}
	if rec != nil && rec.finished {
		ent.finished = true
		if rec.hasStopReason {
			ent.stopReason = rec.stopReason
			ent.hasStopReason = true
		}
	}
	calls[childID] = ent
	return ent
}

func (b *SubagentBridge) assignStep(calls map[string]*entry, ownIndex float64, hasOwnIndex bool) float64 {
	used := map[float64]bool{}
	max := -1.0
	for _, e := range calls {
		if e.hasStep {
			used[e.step] = true
			if e.step > max {
				max = e.step
			}
		}
	}
	if hasOwnIndex && !used[ownIndex] {
		return ownIndex
	}
	next := max + 1
	for used[next] {
		next++
	}
	return next
}

// RefreshRequest builds a single-flight, rate-limited get_subagents request.
func (b *SubagentBridge) RefreshRequest() string {
	now := time.Now()
	if b.refreshPending {
		if now.Sub(b.refreshRequestedAt) < b.refreshStale {
			return ""
		}
		b.refreshPending = false
	}
	if now.Sub(b.lastRefreshAt) < b.refreshMinInterval {
		return ""
	}
	b.refreshPending = true
	b.refreshRequestedAt = now
	b.lastRefreshAt = now
	b.seq++
	payload := struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	}{ID: fmt.Sprintf("ompt3-sub-%d", b.seq), Type: "get_subagents"}
	data, _ := json.Marshal(payload)
	return string(data) + "\n"
}

// PendingCount counts live unfinished children across open (or adopted) task
// calls.
func (b *SubagentBridge) PendingCount() int {
	count := 0
	for _, rec := range b.childRegistry {
		if rec.live && rec.ownerCallID != "" && (b.openCalls[rec.ownerCallID] || b.adoptedCalls[rec.ownerCallID]) {
			count++
		}
	}
	return count
}
