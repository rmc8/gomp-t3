package proxy

import (
	"io"
	"testing"
	"time"

	"github.com/rmc8/gomp-t3/internal/doctor"
	"github.com/rmc8/gomp-t3/internal/modelcatalog"
)

type harness struct {
	pipeline *Pipeline
	clientIn *io.PipeWriter
	client   *lineSink
	childIn  *mockChildIn
	childOut *io.PipeWriter
	cleanup  func()
}

func newHarness(t *testing.T, configure func(*Options)) *harness {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	disabled := false
	models := modelcatalog.New(nil)
	models.SetCachedModels([]modelcatalog.Model{{ID: "glm-5.3-flash", Name: "GLM 5.3 Flash", Provider: "zai"}})
	doc := doctor.New(doctor.DoctorOptions{IssuesEnabled: &disabled, ShimVersion: "1.8.0"})
	clientInR, clientInW := io.Pipe()
	childOutR, childOutW := io.Pipe()
	clientSink := &lineSink{}
	childIn := &mockChildIn{}
	options := Options{
		ClientIn:     clientInR,
		ClientOut:    clientSink,
		ChildIn:      childIn,
		ChildOut:     childOutR,
		Doctor:       doc,
		ModelManager: models,
		OmpPath:      "omp",
		ShimVersion:  "1.8.0",
	}
	if configure != nil {
		configure(&options)
	}
	pipeline := NewPipeline(options)
	pipeline.Start()
	h := &harness{pipeline: pipeline, clientIn: clientInW, client: clientSink, childIn: childIn, childOut: childOutW}
	h.cleanup = func() {
		pipeline.Stop()
		_ = clientInW.Close()
		_ = childOutW.Close()
		doc.Stop()
	}
	t.Cleanup(h.cleanup)
	return h
}

func (h *harness) sendClient(t *testing.T, line string) {
	t.Helper()
	if _, err := h.clientIn.Write([]byte(line + "\n")); err != nil {
		t.Fatalf("client write: %v", err)
	}
}

func (h *harness) sendChild(t *testing.T, line string) {
	t.Helper()
	if _, err := h.childOut.Write([]byte(line + "\n")); err != nil {
		t.Fatalf("child write: %v", err)
	}
}

func waitUntil(t *testing.T, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(1 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func typesOf(frames []map[string]any) []string {
	out := make([]string, 0, len(frames))
	for _, f := range frames {
		if s, ok := f["type"].(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func containsType(frames []map[string]any, typ string) bool {
	for _, f := range frames {
		if f["type"] == typ {
			return true
		}
	}
	return false
}
