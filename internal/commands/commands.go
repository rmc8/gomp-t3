package commands

import (
	"encoding/json"
	"os"
	"strings"
	"sync"
	"time"
)

// SourceMap projects omp's richer command sources onto Pi's source enum.
var SourceMap = map[string]string{
	"builtin":   "extension",
	"extension": "extension",
	"custom":    "prompt",
	"file":      "prompt",
	"skill":     "skill",
}

type pendingRefresh struct {
	id      string
	deliver func()
	timer   *time.Timer
}

// CommandBridge bridges omp's command catalog and local slash-command output.
type CommandBridge struct {
	mu             sync.Mutex
	commands       []map[string]any
	hasCommands    bool
	pendingRefresh *pendingRefresh
	RefreshTimeout time.Duration
	seq            int
	Cwd            string
}

// NewCommandBridge builds a bridge. refreshTimeoutMs <= 0 selects 10s.
func NewCommandBridge(cwd string, refreshTimeoutMs int64) *CommandBridge {
	if refreshTimeoutMs <= 0 {
		refreshTimeoutMs = 10000
	}
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	return &CommandBridge{RefreshTimeout: time.Duration(refreshTimeoutMs) * time.Millisecond, Cwd: cwd}
}

// Result is one downstream frame handling outcome.
type Result struct {
	Handled bool
	Emit    string
}

// HandleDownstreamFrame handles a downstream (omp -> T3) frame.
func (b *CommandBridge) HandleDownstreamFrame(line string) Result {
	if strings.Contains(line, `"available_commands_update"`) {
		var parsed map[string]any
		if err := json.Unmarshal([]byte(line), &parsed); err == nil {
			if parsed["type"] == "available_commands_update" {
				if cmds, ok := parseCommands(parsed["commands"]); ok {
					b.mu.Lock()
					b.commands = EnrichSkillCommands(cmds, b.Cwd)
					b.hasCommands = true
					b.mu.Unlock()
				}
				return Result{Handled: true}
			}
		}
	}

	b.mu.Lock()
	pending := b.pendingRefresh
	b.mu.Unlock()
	if pending != nil && strings.Contains(line, pending.id) {
		var parsed map[string]any
		if err := json.Unmarshal([]byte(line), &parsed); err == nil {
			if parsed["type"] == "response" && parsed["id"] == pending.id {
				var newCmds []map[string]any
				hasNew := false
				if parsed["success"] == true {
					if data, ok := parsed["data"].(map[string]any); ok {
						if cmds, ok := parseCommands(data["commands"]); ok {
							newCmds = EnrichSkillCommands(cmds, b.Cwd)
							hasNew = true
						}
					}
				}
				b.mu.Lock()
				if b.pendingRefresh == pending {
					if hasNew {
						b.commands = newCmds
						b.hasCommands = true
					}
					if b.pendingRefresh.timer != nil {
						b.pendingRefresh.timer.Stop()
					}
					b.pendingRefresh = nil
					b.mu.Unlock()
					pending.deliver()
					return Result{Handled: true}
				}
				b.mu.Unlock()
				return Result{Handled: true}
			}
		}
	}

	if strings.Contains(line, `"command_output"`) {
		var parsed map[string]any
		if err := json.Unmarshal([]byte(line), &parsed); err == nil {
			if parsed["type"] == "command_output" {
				if text, ok := parsed["text"].(string); ok {
					clean := ansiRe.ReplaceAllString(text, "")
					clean = strings.ReplaceAll(clean, "\r", "")
					block := ToMarkdownBlock(clean)
					if block != "" {
						payload := map[string]any{
							"type": "message_update",
							"assistantMessageEvent": map[string]any{
								"type":         "text_end",
								"contentIndex": 0,
								"content":      block,
							},
						}
						data, _ := json.Marshal(payload)
						return Result{Handled: true, Emit: string(data) + "\n"}
					}
					return Result{Handled: true}
				}
			}
		}
	}
	return Result{}
}

func parseCommands(v any) ([]map[string]any, bool) {
	arr, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]map[string]any, 0, len(arr))
	for _, item := range arr {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		} else {
			out = append(out, map[string]any{})
		}
	}
	return out, true
}
