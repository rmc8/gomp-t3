package contractprobe

import (
	"encoding/json"
	"fmt"
	"strconv"
)

func (s *probeSession) runChecks() {
	defer func() {
		if r := recover(); r != nil {
			for len(s.results) < len(CheckNames) {
				s.fail(len(s.results), fmt.Sprint(r))
			}
		}
	}()

	ready, readyFailure := s.checkReady()
	if ready == nil {
		for index := 1; index < len(CheckNames)-1; index++ {
			s.fail(index, readyFailure)
		}
	} else {
		s.checkSubscription()
		s.sendRequest(probeCommandsID, "get_commands")
		s.sendRequest(probeStateID, "get_state")
		s.sendRequest(probeModelsID, "get_available_models")
		s.sendRequest(probeSessionStatsID, "get_session_stats")
		s.sendRequest(probeLastTextID, "get_last_assistant_text")
		s.checkCommands()
		s.checkState()
		s.checkModels()
		s.checkSessionStats()
		s.checkLastAssistantText()
	}
	s.checkShutdown()
}

func (s *probeSession) checkReady() (*frameEntry, string) {
	if s.cmd == nil || s.spawnErr != nil {
		base := "launcher could not be spawned"
		if s.spawnErr != nil {
			base = s.spawnErr.Error()
		}
		s.fail(0, base)
		return nil, base
	}
	outcome := s.st.waitFor(func(f map[string]any) bool { return f["type"] == "ready" }, s.timeout, s.deadline)
	if outcome.entry == nil {
		base := s.waitFailureBase(outcome)
		s.fail(0, base)
		return nil, base
	}
	if !isNumber(outcome.entry.frame["protocolVersion"]) {
		base := "ready frame has no numeric protocolVersion"
		s.fail(0, base)
		return nil, base
	}
	s.record(0, true, "protocolVersion "+jsNumberString(outcome.entry.frame["protocolVersion"]))
	return outcome.entry, ""
}

func (s *probeSession) checkSubscription() {
	outcome := s.st.waitFor(func(f map[string]any) bool {
		return f["type"] == "response" && f["command"] == "set_subagent_subscription"
	}, s.timeout, s.deadline)
	if outcome.entry == nil {
		s.fail(1, s.waitFailureBase(outcome))
		return
	}
	if success, ok := outcome.entry.frame["success"].(bool); !ok || !success {
		s.fail(1, "subscription response reports success !== true")
		return
	}
	s.record(1, true, "accepted")
}

func contains(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

func isNumber(v any) bool {
	switch v.(type) {
	case json.Number, float64, int, int64:
		return true
	}
	return false
}

func isBool(v any) bool {
	_, ok := v.(bool)
	return ok
}

func jsNumberString(v any) string {
	switch n := v.(type) {
	case json.Number:
		if i, err := strconv.ParseInt(n.String(), 10, 64); err == nil {
			return strconv.FormatInt(i, 10)
		}
		return n.String()
	case float64:
		if n == float64(int64(n)) {
			return strconv.FormatInt(int64(n), 10)
		}
		return strconv.FormatFloat(n, 'f', -1, 64)
	case int:
		return strconv.Itoa(n)
	case int64:
		return strconv.FormatInt(n, 10)
	}
	return fmt.Sprint(v)
}
