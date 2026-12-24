package subagent

type toolObs struct {
	observation
	agent         string
	hasAgent      bool
	model         string
	hasModel      bool
	step          float64
	hasStep       bool
	lastIntent    string
	hasLastIntent bool
}

func (b *SubagentBridge) observeEntry(item map[string]any) toolObs {
	var obs toolObs
	if status, ok := stringValue(item["status"]); ok {
		obs.status = status
		obs.hasStatus = true
	}
	if agent, ok := stringValue(item["agent"]); ok && agent != "" {
		obs.agent = agent
		obs.hasAgent = true
	} else if id, ok := stringValue(item["id"]); ok && id != "" {
		obs.agent = id
		obs.hasAgent = true
	} else if index, ok := numberValue(item["index"]); ok {
		obs.agent = "subagent-" + formatNumber(index)
		obs.hasAgent = true
	}
	if obs.agent == "task" {
		if id, ok := stringValue(item["id"]); ok && id != "" {
			obs.agent = id
		}
	}
	if step, ok := numberValue(item["step"]); ok {
		obs.step = step
		obs.hasStep = true
	} else if index, ok := numberValue(item["index"]); ok {
		obs.step = index
		obs.hasStep = true
	}
	finished, stopReason, hasStopReason := terminalOutcome(obs.status)
	if obs.hasStatus && finished {
		obs.finished = true
		if hasStopReason {
			obs.stopReason = stopReason
			obs.hasStopReason = true
		}
	}
	if sr, ok := stringValue(item["stopReason"]); ok && !obs.hasStopReason {
		obs.stopReason = sr
		obs.hasStopReason = true
	}
	if model, ok := stringValue(item["model"]); ok {
		obs.model = model
		obs.hasModel = true
	}
	if intent, ok := stringValue(item["lastIntent"]); ok && intent != "" {
		obs.lastIntent = intent
		obs.hasLastIntent = true
	}
	return obs
}

func (b *SubagentBridge) observeToolRecord(record any, callID string) {
	recMap, ok := record.(map[string]any)
	if !ok {
		return
	}
	details, ok := recMap["details"].(map[string]any)
	if !ok {
		return
	}
	var items []any
	if results, ok := details["results"].([]any); ok {
		items = append(items, results...)
	}
	if progress, ok := details["progress"].([]any); ok {
		items = append(items, progress...)
	}
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		obs := b.observeEntry(item)
		childID, _ := item["id"].(string)
		if childID == "" {
			continue
		}
		rec := b.childRegistry[childID]
		if rec != nil && rec.ownerCallID != "" && rec.ownerCallID != callID {
			conflictObs := observation{
				status: obs.status, hasStatus: obs.hasStatus,
				live: !obs.finished, finished: obs.finished,
				stopReason: obs.stopReason, hasStopReason: obs.hasStopReason,
			}
			b.registerObserved(childID, rec.ownerCallID, rec.step, rec.hasStep, conflictObs)
			if ownerLine := b.ProjectTerminalToOwner(rec, childID, conflictObs); ownerLine != "" {
				b.pendingOwnerLines = append(b.pendingOwnerLines, ownerLine)
			}
			b.reconciliationNeeded = true
			continue
		}
		b.registerFromToolResult(obs, childID, callID)
	}
}

func (b *SubagentBridge) registerFromToolResult(obs toolObs, childID, callID string) {
	rec := b.childRegistry[childID]
	var frozenStep float64
	hasFrozen := false
	if rec != nil && rec.ownerCallID != "" && rec.hasStep {
		frozenStep = rec.step
		hasFrozen = true
	}
	calls := b.subagentsByCall[callID]
	if calls == nil {
		calls = map[string]*entry{}
		b.subagentsByCall[callID] = calls
	}
	_, existed := calls[childID]
	mapped := calls[childID]
	if mapped == nil {
		mapped = b.attachChild(calls, callID, childID, obs.step, obs.hasStep)
	}
	changed := !existed
	if obs.agent != "" && mapped.agent == "" {
		mapped.agent = obs.agent
	}
	if obs.model != "" && mapped.model == "" {
		mapped.model = obs.model
	}
	if obs.lastIntent != "" && mapped._intent != obs.lastIntent {
		mapped._intent = obs.lastIntent
		changed = true
	}
	if obs.finished && !mapped.finished {
		mapped.finished = true
		if obs.hasStopReason {
			mapped.stopReason = obs.stopReason
			mapped.hasStopReason = true
		}
		changed = true
	}
	ownerCall := callID
	step := mapped.step
	hasStep := mapped.hasStep
	if hasFrozen {
		ownerCall = rec.ownerCallID
		step = frozenStep
		hasStep = true
	}
	registerObs := observation{
		status: obs.status, hasStatus: obs.hasStatus,
		live: !mapped.finished, finished: mapped.finished,
	}
	if mapped.finished && mapped.hasStopReason {
		registerObs.stopReason = mapped.stopReason
		registerObs.hasStopReason = true
	}
	b.registerObserved(childID, ownerCall, step, hasStep, registerObs)
	if changed && b.openCalls[callID] {
		b.pendingOwnerLines = append(b.pendingOwnerLines, b.synthesizeStatus(callID, calls))
	}
}
