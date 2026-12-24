package modelcatalog

import (
	"encoding/json"
	"strings"

	"github.com/rmc8/gomp-t3/internal/frames"
)

// CreateModelResponse synthesizes a valid T3 ModelInfo RPC response.
func (m *ModelCatalogManager) CreateModelResponse(reqID any, ompPath string) string {
	m.mu.Lock()
	models := m.cachedModels
	if models == nil {
		m.mu.Unlock()
		models = m.GetModels(ompPath)
	} else {
		m.mu.Unlock()
	}
	m.mu.Lock()
	stale := m.ServingStale
	m.mu.Unlock()
	resp := ModelResponse{
		ID:      frames.MarshalID(reqID),
		Type:    "response",
		Command: "get_available_models",
		Success: true,
		Stale:   stale,
		Models:  models,
	}
	resp.Data.Models = models
	data, _ := json.Marshal(resp)
	return string(data) + "\n"
}

// UpstreamResult is the interception result for one upstream line.
type UpstreamResult struct {
	Intercepted bool
	Response    string
}

// HandleUpstreamFrame intercepts get_available_models requests from T3.
func (m *ModelCatalogManager) HandleUpstreamFrame(line, ompPath string) UpstreamResult {
	if frames.FrameHas(line, "type", "get_available_models") {
		id, present := frames.RequestIDOf(line)
		if !present || id == nil {
			id = "1"
		}
		return UpstreamResult{Intercepted: true, Response: m.CreateModelResponse(id, ompPath)}
	}
	return UpstreamResult{}
}

// MarshalResponseForTest exposes JSON encoding used by tests.
func (r ModelResponse) Marshal() string {
	data, _ := json.Marshal(r)
	return strings.TrimSuffix(string(data), "\n")
}
