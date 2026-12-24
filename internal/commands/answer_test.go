package commands

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAnswerGetCommandsWarmAndCold(t *testing.T) {
	b := NewCommandBridge(t.TempDir(), 0)
	b.HandleDownstreamFrame(`{"type":"available_commands_update","commands":` + catalogJSON + `}`)
	sent := 0
	var answer string
	b.AnswerGetCommands("req-7", func(string) { sent++ }, func(s string) { answer = s })
	if sent != 0 {
		t.Fatal("warm cache touched omp")
	}
	var parsed map[string]any
	_ = json.Unmarshal([]byte(answer), &parsed)
	if parsed["id"] != "req-7" || parsed["type"] != "response" || parsed["command"] != "get_commands" || parsed["success"] != true {
		t.Fatalf("answer = %s", answer)
	}
	data := parsed["data"].(map[string]any)
	cmds := data["commands"].([]any)
	if len(cmds) != 8 || cmds[0].(map[string]any)["source"] != "extension" || cmds[2].(map[string]any)["name"] != "skill:commit" {
		t.Fatalf("translated commands = %v", cmds)
	}

	cold := NewCommandBridge(t.TempDir(), 500)
	var sentLines []string
	var mu sync.Mutex
	var coldAnswer string
	cold.AnswerGetCommands(int64(42), func(line string) {
		mu.Lock()
		sentLines = append(sentLines, line)
		mu.Unlock()
	}, func(s string) {
		mu.Lock()
		coldAnswer = s
		mu.Unlock()
	})
	mu.Lock()
	if coldAnswer != "" {
		t.Fatal("cold answer should be deferred")
	}
	if len(sentLines) != 1 {
		t.Fatalf("injected lines = %v", sentLines)
	}
	var injected map[string]any
	_ = json.Unmarshal([]byte(sentLines[0]), &injected)
	if injected["type"] != "get_available_commands" || !strings.HasPrefix(injected["id"].(string), "ompt3-cmds-") {
		t.Fatalf("injected = %v", injected)
	}
	mu.Unlock()
	refreshID := injected["id"].(string)
	res := cold.HandleDownstreamFrame(`{"id":` + mustJSON(t, refreshID) + `,"type":"response","success":true,"data":{"commands":` + catalogJSON + `}}`)
	if !res.Handled || res.Emit != "" {
		t.Fatalf("refresh response = %+v", res)
	}
	mu.Lock()
	var parsedCold map[string]any
	_ = json.Unmarshal([]byte(coldAnswer), &parsedCold)
	mu.Unlock()
	if parsedCold["id"] != float64(42) {
		t.Fatalf("cold answer id = %v", parsedCold["id"])
	}
	dataCold := parsedCold["data"].(map[string]any)
	if len(dataCold["commands"].([]any)) != 8 {
		t.Fatalf("cold commands = %v", dataCold["commands"])
	}
}

func TestColdTimeoutAndDispose(t *testing.T) {
	b := NewCommandBridge(t.TempDir(), 20)
	var mu sync.Mutex
	var answer string
	b.AnswerGetCommands("late", func(string) {}, func(s string) {
		mu.Lock()
		answer = s
		mu.Unlock()
	})
	mu.Lock()
	early := answer
	mu.Unlock()
	if early != "" {
		t.Fatal("answered early")
	}
	time.Sleep(60 * time.Millisecond)
	mu.Lock()
	parsed := map[string]any{}
	_ = json.Unmarshal([]byte(answer), &parsed)
	mu.Unlock()
	if parsed["id"] != "late" {
		t.Fatalf("timeout answer = %s", answer)
	}
	cmds := parsed["data"].(map[string]any)["commands"].([]any)
	if len(cmds) != 0 {
		t.Fatalf("timeout commands = %v", cmds)
	}

	d := NewCommandBridge(t.TempDir(), 20)
	var dmu sync.Mutex
	var dAnswer string
	d.AnswerGetCommands("stopped", func(string) {}, func(s string) {
		dmu.Lock()
		dAnswer = s
		dmu.Unlock()
	})
	d.Dispose()
	time.Sleep(60 * time.Millisecond)
	dmu.Lock()
	if dAnswer != "" {
		t.Fatal("dispose did not cancel delivery")
	}
	dmu.Unlock()
	if d.PendingRefresh() {
		t.Fatal("pending refresh not cleared")
	}
}
