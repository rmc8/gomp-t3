package proxy

import (
	"encoding/json"
	"strings"

	"github.com/rmc8/gomp-t3/internal/frames"
)

func (P *Pipeline) handleUpstream(line string) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return
	}
	P.mu.Lock()
	defer P.mu.Unlock()
	if P.stopped {
		return
	}

	if emit := P.settlement.HandleUpstreamFrame(trimmed); emit != "" {
		P.writeClient(emit)
	}
	if promptDetectRe.MatchString(trimmed) && !abortAndPromptDetectRe.MatchString(trimmed) {
		P.subagents.DisarmAbort()
	}

	modelResult := P.models.HandleUpstreamFrame(trimmed, P.ompPath)
	if modelResult.Intercepted && modelResult.Response != "" {
		P.writeClient(modelResult.Response)
		return
	}

	if frames.FrameHas(trimmed, "type", "get_commands") {
		id, present := frames.RequestIDOf(trimmed)
		var reqID any = "1"
		if present && id != nil {
			reqID = id
		}
		P.commandBridge.AnswerGetCommands(
			reqID,
			func(line string) { P.writeChild(line) },
			func(answer string) { P.writeClient(answer) },
		)
		return
	}

	if frames.FrameHas(trimmed, "type", "set_model") {
		dec := json.NewDecoder(strings.NewReader(trimmed))
		dec.UseNumber()
		var parsed map[string]any
		if err := dec.Decode(&parsed); err == nil && parsed != nil {
			if parsed["type"] == "set_model" && truthy(parsed["provider"]) {
				if modelID, ok := parsed["modelId"].(string); ok {
					provider, _ := parsed["provider"].(string)
					cleanID := frames.StripProviderPrefix(modelID, provider)
					if cleanID != modelID {
						parsed["modelId"] = cleanID
						data, _ := json.Marshal(parsed)
						P.writeChild(string(data) + "\n")
						return
					}
				}
			}
		}
	}

	P.writeChild(line + "\n")
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case json.Number:
		f, err := x.Float64()
		return err == nil && f != 0
	case float64:
		return x != 0
	default:
		return true
	}
}
