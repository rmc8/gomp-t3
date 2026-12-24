package contractprobe

import (
	"fmt"
	"time"

	"github.com/rmc8/gomp-t3/internal/frames"
)

func (s *probeSession) checkCommands() {
	outcome := s.st.waitFor(func(f map[string]any) bool {
		return f["type"] == "response" && f["id"] == probeCommandsID
	}, s.timeout, s.deadline)
	if outcome.entry == nil {
		s.fail(2, s.waitFailureBase(outcome))
		return
	}
	frame := outcome.entry.frame
	var commands []any
	hasCommands := false
	if data, ok := frame["data"].(map[string]any); ok {
		if cmds, ok := data["commands"].([]any); ok {
			commands = cmds
			hasCommands = true
		}
	}
	success, _ := frame["success"].(bool)
	if !success {
		s.fail(2, "get_commands answer reports success !== true")
		return
	}
	if !hasCommands || len(commands) == 0 {
		s.fail(2, "get_commands answer has an empty commands list")
		return
	}
	for _, raw := range commands {
		cmdMap, _ := raw.(map[string]any)
		if cmdMap == nil {
			s.fail(2, "command source missing is not one of extension, prompt, skill")
			return
		}
		source, present := cmdMap["source"]
		if !present {
			s.fail(2, "command source missing is not one of extension, prompt, skill")
			return
		}
		if src, ok := source.(string); ok && contains(CommandSources, src) {
			continue
		}
		s.fail(2, fmt.Sprintf("command source %s is not one of extension, prompt, skill", frames.JSONString(source)))
		return
	}
	s.record(2, true, fmt.Sprintf("%d commands", len(commands)))
}

func (s *probeSession) checkState() {
	outcome := s.st.waitFor(func(f map[string]any) bool {
		return f["type"] == "response" && f["id"] == probeStateID
	}, s.timeout, s.deadline)
	if outcome.entry == nil {
		s.fail(3, s.waitFailureBase(outcome))
		return
	}
	frame := outcome.entry.frame
	success, _ := frame["success"].(bool)
	data, dataOK := frame["data"].(map[string]any)
	if !success {
		s.fail(3, "get_state answer reports success !== true")
		return
	}
	if !dataOK || data == nil {
		s.fail(3, "get_state answer has no data object")
		return
	}
	missing := ""
	switch {
	case !isBool(data["isStreaming"]):
		missing = "isStreaming"
	case !isBool(data["isCompacting"]):
		missing = "isCompacting"
	case !isNumber(data["queuedMessageCount"]):
		missing = "queuedMessageCount"
	case !isNumber(data["pendingMessageCount"]):
		missing = "pendingMessageCount"
	}
	if missing != "" {
		s.fail(3, "get_state data is missing "+missing)
		return
	}
	s.record(3, true, "settle probe fields present")
}

func (s *probeSession) checkModels() {
	outcome := s.st.waitFor(func(f map[string]any) bool {
		return f["type"] == "response" && f["id"] == probeModelsID
	}, s.timeout, s.deadline)
	if outcome.entry == nil {
		s.fail(4, s.waitFailureBase(outcome))
		return
	}
	frame := outcome.entry.frame
	line := outcome.entry.line
	bytes := len([]byte(line))
	var models []any
	hasModels := false
	if m, ok := frame["models"].([]any); ok && len(m) > 0 {
		models = m
		hasModels = true
	} else if data, ok := frame["data"].(map[string]any); ok {
		if m, ok := data["models"].([]any); ok && len(m) > 0 {
			models = m
			hasModels = true
		}
	}
	success := true
	if v, present := frame["success"]; present {
		if b, ok := v.(bool); ok && !b {
			success = false
		}
	}
	if !success {
		s.fail(4, "get_available_models answer reports success false")
		return
	}
	if !hasModels || len(models) == 0 {
		s.fail(4, "get_available_models answer has no models list")
		return
	}
	if bytes >= FrameLimitBytes {
		s.fail(4, fmt.Sprintf("models answer is %d bytes, past T3 Code's %d-byte frame limit", bytes, FrameLimitBytes))
		return
	}
	s.record(4, true, fmt.Sprintf("%d models, %.1f KB", len(models), float64(bytes)/1024))
}

func (s *probeSession) checkShutdown() {
	if s.inW != nil {
		_ = s.inW.Close()
	}
	if s.spawnErr != nil {
		s.fail(5, s.spawnErr.Error())
		return
	}
	s.st.mu.Lock()
	exitNow := s.st.exit
	s.st.mu.Unlock()
	if exitNow != nil {
		s.applyExit(5, *exitNow)
		return
	}
	bound := time.Until(s.deadline)
	if bound > s.timeout {
		bound = s.timeout
	}
	if bound <= 0 {
		s.fail(5, "timed out after 0 ms")
		return
	}
	timer := time.NewTimer(bound)
	exited := false
	select {
	case <-s.st.exitCh:
		exited = true
	case <-timer.C:
	}
	timer.Stop()
	if !exited {
		ms := int(bound / time.Millisecond)
		if ms < 0 {
			ms = 0
		}
		s.fail(5, fmt.Sprintf("timed out after %d ms", ms))
		return
	}
	s.st.mu.Lock()
	info := *s.st.exit
	s.st.mu.Unlock()
	s.applyExit(5, info)
}
