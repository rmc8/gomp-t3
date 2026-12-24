package commands

import (
	"encoding/json"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/rmc8/gomp-t3/internal/frames"
)

func (b *CommandBridge) AnswerGetCommands(reqID any, sendToOmp func(string), done func(string)) {
	b.mu.Lock()
	if b.hasCommands {
		answer := b.responseLocked(reqID)
		b.mu.Unlock()
		done(answer)
		return
	}
	if b.pendingRefresh != nil {
		answer := b.responseLocked(reqID)
		b.mu.Unlock()
		done(answer)
		return
	}
	b.seq++
	refreshID := fmt.Sprintf("ompt3-cmds-%d", b.seq)
	var settled atomic.Bool
	finish := func() {
		if !settled.CompareAndSwap(false, true) {
			return
		}
		b.mu.Lock()
		answer := b.responseLocked(reqID)
		b.mu.Unlock()
		done(answer)
	}
	pending := &pendingRefresh{id: refreshID, deliver: finish}
	pending.timer = time.AfterFunc(b.RefreshTimeout, func() {
		b.mu.Lock()
		if b.pendingRefresh != pending {
			b.mu.Unlock()
			return
		}
		if b.pendingRefresh.timer != nil {
			b.pendingRefresh.timer.Stop()
		}
		b.pendingRefresh = nil
		b.mu.Unlock()
		finish()
	})
	b.pendingRefresh = pending
	b.mu.Unlock()
	sendToOmp(fmt.Sprintf(`{"id":%s,"type":"get_available_commands"}`+"\n", frames.JSONString(refreshID)))
}

// Dispose cancels a pending catalog refresh.
func (b *CommandBridge) Dispose() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.pendingRefresh != nil {
		if b.pendingRefresh.timer != nil {
			b.pendingRefresh.timer.Stop()
		}
		b.pendingRefresh = nil
	}
}

func (b *CommandBridge) responseLocked(reqID any) string {
	payload := struct {
		ID      json.RawMessage `json:"id"`
		Type    string          `json:"type"`
		Command string          `json:"command"`
		Success bool            `json:"success"`
		Data    struct {
			Commands []map[string]any `json:"commands"`
		} `json:"data"`
	}{
		ID:      frames.MarshalID(reqID),
		Type:    "response",
		Command: "get_commands",
		Success: true,
	}
	payload.Data.Commands = b.translateLocked()
	if payload.Data.Commands == nil {
		payload.Data.Commands = []map[string]any{}
	}
	data, _ := json.Marshal(payload)
	return string(data) + "\n"
}

func (b *CommandBridge) translateLocked() []map[string]any {
	return b.Translate(b.commands)
}

// Translate projects omp's catalog onto Pi's RpcSlashCommand shape.
func (b *CommandBridge) Translate(commands []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(commands))
	for _, cmd := range commands {
		projected := map[string]any{
			"description": "",
			"source":      "extension",
		}
		if name, ok := cmd["name"]; ok {
			projected["name"] = name
		}
		if desc, ok := cmd["description"]; ok && truthy(desc) {
			projected["description"] = desc
		}
		if source, ok := cmd["source"].(string); ok {
			if mapped, ok := SourceMap[source]; ok {
				projected["source"] = mapped
			}
		}
		if p, ok := cmd["path"]; ok && truthy(p) {
			projected["path"] = p
		}
		if info, ok := cmd["sourceInfo"].(map[string]any); ok && info != nil {
			projected["sourceInfo"] = info
		}
		if input, ok := cmd["input"].(map[string]any); ok {
			if hint, ok := input["hint"].(string); ok && hint != "" {
				projected["input"] = map[string]any{"hint": hint}
			}
		}
		out = append(out, projected)
	}
	return out
}

// Commands returns the cached raw catalog (nil when cold).
func (b *CommandBridge) Commands() []map[string]any {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.commands
}

// PendingRefresh exposes whether a refresh is in flight (diagnostics/tests).
func (b *CommandBridge) PendingRefresh() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.pendingRefresh != nil
}
