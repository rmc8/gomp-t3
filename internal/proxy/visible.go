package proxy

import (
	"encoding/json"
	"strings"
)

// isAsyncResult reports whether message is one of omp's internal background
// job wake instructions rather than a user-facing chat message.
func isAsyncResult(message any) bool {
	msg, ok := message.(map[string]any)
	if !ok {
		return false
	}
	return msg["role"] == "custom" && msg["customType"] == "async-result"
}

// visibleMessageLine removes omp's async-result messages from downstream
// events and history replies while leaving user-facing notifications and all
// other frames untouched. It returns ("", false) when the whole line should be
// suppressed.
func visibleMessageLine(line string) (string, bool) {
	if !strings.Contains(line, `"async-result"`) {
		return line, true
	}
	dec := json.NewDecoder(strings.NewReader(line))
	dec.UseNumber()
	var raw any
	if err := dec.Decode(&raw); err != nil {
		return line, true
	}
	frame, ok := raw.(map[string]any)
	if !ok {
		return line, true
	}
	typ, _ := frame["type"].(string)
	var container map[string]any
	switch typ {
	case "message_start", "message_update", "message_end":
		if isAsyncResult(frame["message"]) {
			return "", false
		}
		return line, true
	case "agent_end":
		container = frame
	case "response":
		command, _ := frame["command"].(string)
		if command != "get_messages" && command != "get_messages_page" {
			return line, true
		}
		data, ok := frame["data"].(map[string]any)
		if !ok {
			return line, true
		}
		container = data
	default:
		return line, true
	}
	messages, ok := container["messages"].([]any)
	if !ok {
		return line, true
	}
	kept := make([]any, 0, len(messages))
	removed := false
	for _, message := range messages {
		if isAsyncResult(message) {
			removed = true
			continue
		}
		kept = append(kept, message)
	}
	if !removed {
		return line, true
	}
	container["messages"] = kept
	data, err := json.Marshal(frame)
	if err != nil {
		return line, true
	}
	return string(data), true
}
