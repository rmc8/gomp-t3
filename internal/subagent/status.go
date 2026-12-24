package subagent

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

func formatNumber(n float64) string {
	if n == math.Trunc(n) {
		return strconv.FormatInt(int64(n), 10)
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

func (b *SubagentBridge) statusLine(calls map[string]*entry) string {
	type item struct {
		id string
		e  *entry
	}
	kids := make([]item, 0, len(calls))
	for id, e := range calls {
		kids = append(kids, item{id, e})
	}
	sort.Slice(kids, func(i, j int) bool {
		if kids[i].e.step != kids[j].e.step {
			return kids[i].e.step < kids[j].e.step
		}
		return kids[i].id < kids[j].id
	})
	done := make([]item, 0)
	live := make([]item, 0)
	for _, k := range kids {
		if k.e.finished {
			done = append(done, k)
		} else {
			live = append(live, k)
		}
	}
	failed := 0
	for _, k := range done {
		if k.e.hasStopReason {
			failed++
		}
	}
	if len(live) == 0 {
		text := fmt.Sprintf("%d/%d done", len(done), len(kids))
		if failed > 0 {
			text += fmt.Sprintf(" · %d failed/aborted", failed)
		}
		return text
	}
	seg := func(k item) string {
		name := k.e.agent
		if name == "" {
			name = k.id
		}
		model := ""
		if k.e.model != "" {
			model = k.e.model
			if idx := strings.LastIndex(model, "/"); idx >= 0 {
				model = model[idx+1:]
			}
			model = " (" + model + ")"
		}
		note := k.e._intent
		if note == "" {
			note = k.e._text
		}
		s := name + model
		if note != "" {
			s = s + ": " + note
		}
		if len([]rune(s)) > 90 {
			s = truncateRunes(s, 87) + "…"
		}
		return s
	}
	shownCount := len(live)
	if shownCount > 3 {
		shownCount = 3
	}
	parts := make([]string, 0, shownCount)
	for i := range shownCount {
		parts = append(parts, seg(live[i]))
	}
	more := ""
	if len(live) > 3 {
		more = fmt.Sprintf(" · +%d", len(live)-3)
	}
	return fmt.Sprintf("%d/%d done · running: %s%s", len(done), len(kids), strings.Join(parts, " · "), more)
}

type contentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type statusFrame struct {
	Type          string `json:"type"`
	ToolCallID    string `json:"toolCallId"`
	ToolName      string `json:"toolName"`
	PartialResult struct {
		Content []contentBlock `json:"content"`
	} `json:"partialResult"`
}

func (b *SubagentBridge) synthesizeStatus(callID string, calls map[string]*entry) string {
	frame := statusFrame{Type: "tool_execution_update", ToolCallID: callID, ToolName: "task"}
	frame.PartialResult.Content = []contentBlock{{Type: "text", Text: b.statusLine(calls)}}
	data, _ := json.Marshal(frame)
	return string(data) + "\n"
}
