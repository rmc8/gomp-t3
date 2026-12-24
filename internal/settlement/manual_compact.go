package settlement

import (
	"encoding/json"
	"math"

	"github.com/rmc8/gomp-t3/internal/frames"
)

type compactionResult struct {
	Summary      string `json:"summary"`
	TokensBefore *int64 `json:"tokensBefore,omitempty"`
}

type compactionEnd struct {
	Type         string            `json:"type"`
	Aborted      bool              `json:"aborted"`
	WillRetry    bool              `json:"willRetry"`
	Result       *compactionResult `json:"result,omitempty"`
	ErrorMessage string            `json:"errorMessage,omitempty"`
}

func compactionEndLine(end compactionEnd) string {
	b, _ := json.Marshal(end)
	return string(b) + "\n"
}

// HandleManualCompactResponse completes the synthesized manual-compaction
// event pair around omp's compact response.
func (t *SettlementTracker) HandleManualCompactResponse(line string) Result {
	if !t.pendingManualCompact {
		return Result{}
	}
	if !frames.FrameHas(line, "type", "response") {
		return Result{}
	}
	if !frames.FrameHas(line, "command", "compact") {
		return Result{}
	}
	t.pendingManualCompact = false
	skipped := t.manualCompactSkipped
	aborted := t.manualCompactAborted
	rememberedError := t.manualCompactErrorMessage
	t.manualCompactSkipped = false
	t.manualCompactAborted = false
	t.manualCompactErrorMessage = ""

	parsed, parsedOK := decodeObject(line)
	responseError := ""
	if parsedOK {
		if e, ok := parsed["error"].(string); ok && e != "" {
			responseError = e
		}
	}

	if skipped {
		summary := responseError
		if summary == "" {
			summary = rememberedError
		}
		if summary == "" {
			summary = "Context compacted."
		}
		end := compactionEnd{Type: "compaction_end", Result: &compactionResult{Summary: summary}}
		return Result{Handled: true, Emit: line + "\n" + compactionEndLine(end)}
	}
	if aborted {
		end := compactionEnd{Type: "compaction_end", Aborted: true}
		return Result{Handled: true, Emit: compactionEndLine(end) + line + "\n"}
	}

	if parsedOK {
		if success, ok := parsed["success"].(bool); ok && !success {
			msg := ""
			if e, ok := parsed["error"].(string); ok && e != "" {
				msg = e
			}
			if msg == "" {
				msg = "omp context compaction failed."
			}
			return Result{Handled: true, Emit: compactionEndLine(compactionEnd{
				Type: "compaction_end", ErrorMessage: msg,
			}) + line + "\n"}
		}
		var data map[string]any
		if d, ok := parsed["data"].(map[string]any); ok {
			data = d
		}
		if data == nil {
			data = map[string]any{}
		}
		summary := "Context compacted."
		if s, ok := data["summary"].(string); ok && s != "" {
			summary = s
		}
		result := &compactionResult{Summary: summary}
		if n, ok := numberOf(data["tokensBefore"]); ok && n >= 0 {
			whole := int64(math.Floor(n))
			result.TokensBefore = &whole
		}
		end := compactionEnd{Type: "compaction_end", Result: result}
		return Result{Handled: true, Emit: compactionEndLine(end) + line + "\n"}
	}
	return Result{Handled: true, Emit: compactionEndLine(compactionEnd{
		Type: "compaction_end", ErrorMessage: "omp context compaction ended unexpectedly.",
	}) + line + "\n"}
}
