package subagent

func (b *SubagentBridge) resolveCallID(explicit, childID string) string {
	if rec := b.childRegistry[childID]; rec != nil && rec.ownerCallID != "" {
		if explicit != "" && b.taskCalls[explicit] && explicit != rec.ownerCallID {
			return ""
		}
		return rec.ownerCallID
	}
	if explicit != "" && !b.nonTaskCalls[explicit] {
		return explicit
	}
	if len(b.adoptedCalls) > 0 {
		return ""
	}
	sole := ""
	soleCount := 0
	for call := range b.taskCalls {
		sole = call
		soleCount++
	}
	if soleCount == 1 {
		return sole
	}
	return ""
}

func (b *SubagentBridge) applyStatus(ent *entry, status string, present bool) {
	if !present || ent.finished {
		return
	}
	finished, stopReason, hasStopReason := terminalOutcome(status)
	if !finished {
		return
	}
	ent.finished = true
	if hasStopReason {
		ent.stopReason = stopReason
		ent.hasStopReason = true
	}
}

func (b *SubagentBridge) mergeChildIdentity(ent *entry, childID string, name any, progress map[string]any) bool {
	changed := false
	if s, ok := name.(string); ok && s != "" {
		agent := s
		if agent == "task" {
			agent = childID
		}
		if ent.agent != agent {
			ent.agent = agent
			changed = true
		}
	}
	model := ""
	if s, ok := stringValue(progress["resolvedModelIdentity"]); ok && s != "" {
		model = s
	} else if s, ok := stringValue(progress["resolvedModel"]); ok && s != "" {
		model = s
	}
	if model != "" && ent.model != model {
		ent.model = model
		changed = true
	}
	if s, ok := stringValue(progress["lastIntent"]); ok && s != "" {
		ent._intent = s
	}
	if s, ok := stringValue(progress["recentOutput"]); ok && s != "" {
		ent._text = s
	}
	return changed
}
