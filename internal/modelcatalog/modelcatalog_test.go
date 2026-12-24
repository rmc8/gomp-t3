package modelcatalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func decodeAny(t *testing.T, raw string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestPruneModels(t *testing.T) {
	m := New(nil)
	raw := decodeAny(t, `[
	  {"provider":"zai","id":"glm-5.3-flash","selector":"zai/glm-5.3-flash","name":"GLM 5.3 Flash","contextWindow":1048576,"maxTokens":131072,"reasoning":true,"thinking":["low","high","max"],"cost":{"input":0.1},"pricingStatus":"fixed"},
	  {"provider":"anthropic","id":"claude-3-5-sonnet","name":"Claude 3.5 Sonnet","contextWindow":200000,"maxTokens":8192,"reasoning":true,"thinking":["high"]},
	  {"provider":"openrouter","id":"openrouter/deepseek/deepseek-v4.1-flash","name":"DeepSeek V4.1 Flash"}
	]`)
	pruned := m.PruneModels(raw)
	if len(pruned) != 3 {
		t.Fatalf("len = %d", len(pruned))
	}
	p0 := pruned[0]
	if p0.ID != "glm-5.3-flash" || p0.Name != "GLM 5.3 Flash" || p0.Provider != "zai" {
		t.Fatalf("p0 = %+v", p0)
	}
	if p0.ContextWindow == nil || *p0.ContextWindow != 1048576 || p0.MaxTokens == nil || *p0.MaxTokens != 131072 {
		t.Fatalf("p0 numbers = %+v", p0)
	}
	if p0.Reasoning == nil || !*p0.Reasoning {
		t.Fatal("reasoning should be true")
	}
	if p0.ThinkingLevelMap["off"] != nil || p0.ThinkingLevelMap["low"] == nil || *p0.ThinkingLevelMap["low"] != "low" ||
		p0.ThinkingLevelMap["medium"] != nil || p0.ThinkingLevelMap["high"] == nil || p0.ThinkingLevelMap["xhigh"] != nil ||
		p0.ThinkingLevelMap["max"] == nil || *p0.ThinkingLevelMap["max"] != "max" {
		t.Fatalf("tlm = %v", p0.ThinkingLevelMap)
	}
	if pruned[2].ID != "deepseek/deepseek-v4.1-flash" || pruned[2].Provider != "openrouter" {
		t.Fatalf("prefix pruning = %+v", pruned[2])
	}
	// Boolean thinking form.
	braw := decodeAny(t, `[{"provider":"x","id":"m","thinking":true}]`)
	bp := m.PruneModels(braw)[0]
	if bp.ThinkingLevelMap["low"] == nil || *bp.ThinkingLevelMap["low"] != "low" {
		t.Fatalf("boolean thinking map = %v", bp.ThinkingLevelMap)
	}
	// Null / wrong shapes.
	if got := m.PruneModels(nil); len(got) != 0 {
		t.Fatalf("nil = %v", got)
	}
	if got := m.PruneModels("x"); len(got) != 0 {
		t.Fatalf("string = %v", got)
	}
}

func TestCreateModelResponseAndIDs(t *testing.T) {
	m := New(nil)
	m.SetCachedModels([]Model{{ID: "glm-5.3-flash", Name: "GLM 5.3 Flash", Provider: "zai"}})
	resp := m.CreateModelResponse("req-123", "omp")
	parsed := map[string]any{}
	if err := json.Unmarshal([]byte(resp), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["id"] != "req-123" || parsed["type"] != "response" || parsed["command"] != "get_available_models" || parsed["success"] != true {
		t.Fatalf("resp = %s", resp)
	}
	if _, has := parsed["stale"]; has {
		t.Fatal("fresh response must not carry stale")
	}
	out := m.HandleUpstreamFrame(`{"type": "get_available_models", "id": "test-req"}`, "omp")
	if !out.Intercepted || out.Response == "" {
		t.Fatal("must intercept")
	}
	var got map[string]any
	_ = json.Unmarshal([]byte(out.Response), &got)
	if got["id"] != "test-req" {
		t.Fatalf("id = %v", got["id"])
	}
	num := m.CreateModelResponse(int64(42), "omp")
	var gotNum map[string]any
	_ = json.Unmarshal([]byte(num), &gotNum)
	if gotNum["id"] != float64(42) {
		t.Fatalf("numeric id = %#v", gotNum["id"])
	}
	missing := m.HandleUpstreamFrame(`{"type": "get_available_models"}`, "omp")
	var gotMissing map[string]any
	_ = json.Unmarshal([]byte(missing.Response), &gotMissing)
	if gotMissing["id"] != "1" {
		t.Fatalf("missing id fallback = %#v", gotMissing["id"])
	}
}

func TestModelPayloadSizeUnderLimit(t *testing.T) {
	m := New(nil)
	models := make([]Model, 0, 100)
	for i := range 100 {
		models = append(models, Model{ID: "model-" + strconv.Itoa(i), Name: "Model " + strconv.Itoa(i), Provider: "provider" + strconv.Itoa(i)})
	}
	m.SetCachedModels(models)
	resp := m.CreateModelResponse("req-123", "omp")
	if len(resp) >= 500*1024 {
		t.Fatalf("payload too large: %d", len(resp))
	}
}

func TestPersistenceFallback(t *testing.T) {
	cacheDir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheDir)
	fakeOmp := filepath.Join(cacheDir, "fake-omp")
	script := "#!/bin/sh\necho '{\"models\":[{\"provider\":\"zai\",\"id\":\"glm-x\",\"name\":\"GLM X\",\"contextWindow\":100,\"thinking\":[\"low\",\"high\"]}]}'\n"
	if err := os.WriteFile(fakeOmp, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	m := New(nil)
	models := m.GetModels(fakeOmp)
	if len(models) != 1 || models[0].ID != "glm-x" || m.ServingStale {
		t.Fatalf("models=%+v stale=%v", models, m.ServingStale)
	}
	if _, err := os.Stat(filepath.Join(cacheDir, "omp-t3", "models.json")); err != nil {
		t.Fatalf("persist missing: %v", err)
	}
	m2 := New(nil)
	stale := m2.GetModels("/nonexistent/omp")
	if len(stale) != 1 || stale[0].ID != "glm-x" || !m2.ServingStale {
		t.Fatalf("stale=%+v servingStale=%v", stale, m2.ServingStale)
	}
	resp := m2.CreateModelResponse("r1", "/nonexistent/omp")
	var parsed map[string]any
	_ = json.Unmarshal([]byte(resp), &parsed)
	if parsed["stale"] != true {
		t.Fatalf("response stale flag missing: %s", resp)
	}
	emptyCache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", emptyCache)
	m3 := New(nil)
	fallback := m3.GetModels("/nonexistent/omp")
	if len(fallback) < 1 || !m3.ServingStale {
		t.Fatalf("fallback=%+v stale=%v", fallback, m3.ServingStale)
	}
}

func TestDiscoveryFailureReportsErrorCallback(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	called := false
	m := New(func(err error) { called = true })
	_ = m.GetModels("/nonexistent/omp")
	if !called {
		t.Fatal("onError callback should run")
	}
}
