package frames

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestFrameHasMatchesBothSpacingsAndNothingElse(t *testing.T) {
	cases := []struct {
		line  string
		field string
		value any
		want  bool
	}{
		{`{"type":"a","id":1}`, "type", "a", true},
		{`{"type": "a","id":1}`, "type", "a", true},
		{`{"type":"ab"}`, "type", "a", false},
		{`{"kind":"a"}`, "type", "a", false},
		{`{"type":"b"}`, "type", "a", false},
		{`notice: frame "type":"a" was logged`, "type", "a", true},
		{`{"skipped":true}`, "skipped", true, true},
	}
	for _, c := range cases {
		if got := FrameHas(c.line, c.field, c.value); got != c.want {
			t.Errorf("FrameHas(%q, %q, %v) = %v, want %v", c.line, c.field, c.value, got, c.want)
		}
	}
}

func TestRequestIDOfPreservesType(t *testing.T) {
	if v, ok := RequestIDOf(`{"type":"get_commands","id":7}`); !ok || v != int64(7) {
		t.Fatalf("numeric id = %#v, %v", v, ok)
	}
	if v, ok := RequestIDOf(`{"type":"get_commands","id":"req-9"}`); !ok || v != "req-9" {
		t.Fatalf("string id = %#v, %v", v, ok)
	}
	if _, ok := RequestIDOf(`{"type":"get_commands"}`); ok {
		t.Fatal("missing id should not be present")
	}
	if _, ok := RequestIDOf(`not json at all`); ok {
		t.Fatal("non-json should not be present")
	}
	if v, ok := RequestIDOf(`{"type":"x","id":"late-1"} trailing noise`); !ok || v != "late-1" {
		t.Fatalf("fallback string id = %#v, %v", v, ok)
	}
	if v, ok := RequestIDOf(`{"type":"x","id":42} trailing noise`); !ok || v != int64(42) {
		t.Fatalf("fallback numeric id = %#v, %v", v, ok)
	}
}

func TestStripProviderPrefix(t *testing.T) {
	cases := []struct{ id, provider, want string }{
		{"zai/glm-5", "zai", "glm-5"},
		{"zai/zai/glm-5", "zai", "glm-5"},
		{"openai/gpt", "zai", "openai/gpt"},
		{"zai/", "zai", "zai/"},
	}
	for _, c := range cases {
		if got := StripProviderPrefix(c.id, c.provider); got != c.want {
			t.Errorf("StripProviderPrefix(%q,%q)=%q want %q", c.id, c.provider, got, c.want)
		}
	}
}

func TestAtomicWriteFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "out.yml")
	if err := AtomicWriteFile(file, []byte("hello\n")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil || string(data) != "hello\n" {
		t.Fatalf("read = %q, %v", data, err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "out.yml" {
		t.Fatalf("temp residue: %v", entries)
	}
}

func TestOmpAgentDirHonorsEnvAndDefaults(t *testing.T) {
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(os.TempDir(), "ompt3-custom-agent"))
	if got := OmpAgentDir(); got != filepath.Join(os.TempDir(), "ompt3-custom-agent") {
		t.Fatalf("got %s", got)
	}
	t.Setenv("PI_CODING_AGENT_DIR", "ompt3-relative-agent")
	cwd, _ := os.Getwd()
	if got := OmpAgentDir(); got != filepath.Join(cwd, "ompt3-relative-agent") {
		t.Fatalf("relative resolved = %s", got)
	}
	t.Setenv("PI_CODING_AGENT_DIR", "")
	home, _ := os.UserHomeDir()
	if got := OmpAgentDir(); got != filepath.Join(home, ".omp", "agent") {
		t.Fatalf("default = %s", got)
	}
}

func TestMarshalID(t *testing.T) {
	if string(MarshalID(int64(42))) != "42" {
		t.Fatal("numeric id")
	}
	if string(MarshalID("req")) != `"req"` {
		t.Fatal("string id")
	}
	if !json.Valid(MarshalID(map[string]any{})) {
		t.Fatal("invalid JSON")
	}
}
