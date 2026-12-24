package modelcatalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Model is one pruned ModelInfo entry in T3's Pi dialect.
type Model struct {
	ID               string             `json:"id"`
	Name             string             `json:"name,omitempty"`
	Provider         string             `json:"provider"`
	ContextWindow    *float64           `json:"contextWindow,omitempty"`
	MaxTokens        *float64           `json:"maxTokens,omitempty"`
	Reasoning        *bool              `json:"reasoning,omitempty"`
	ThinkingLevelMap map[string]*string `json:"thinkingLevelMap,omitempty"`
}

// ModelResponse is the get_available_models answer payload.
type ModelResponse struct {
	ID      json.RawMessage `json:"id"`
	Type    string          `json:"type"`
	Command string          `json:"command"`
	Success bool            `json:"success"`
	Stale   bool            `json:"stale,omitempty"`
	Data    struct {
		Models []Model `json:"models"`
	} `json:"data"`
	Models []Model `json:"models"`
}

// ModelCatalogManager caches, prunes, and persists omp's model catalog.
type ModelCatalogManager struct {
	mu           sync.Mutex
	OnError      func(error)
	cachedModels []Model
	lastFetch    time.Time
	CacheTTL     time.Duration
	ServingStale bool
}

func New(onError func(error)) *ModelCatalogManager {
	return &ModelCatalogManager{OnError: onError, CacheTTL: time.Minute}
}

func modelsPersistPath() string {
	cacheDir := os.Getenv("XDG_CACHE_HOME")
	if cacheDir == "" {
		home, _ := os.UserHomeDir()
		cacheDir = filepath.Join(home, ".cache")
	}
	return filepath.Join(cacheDir, "omp-t3", "models.json")
}

// SetCachedModels updates the in-memory cache and persists the catalog.
func (m *ModelCatalogManager) SetCachedModels(models []Model) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.setCachedLocked(models)
}

func (m *ModelCatalogManager) setCachedLocked(models []Model) {
	m.cachedModels = models
	m.lastFetch = time.Now()
	m.ServingStale = false
	persist := struct {
		SavedAt int64   `json:"savedAt"`
		Models  []Model `json:"models"`
	}{SavedAt: time.Now().UnixMilli(), Models: models}
	data, err := json.Marshal(persist)
	if err != nil {
		return
	}
	path := modelsPersistPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	_ = os.WriteFile(path, data, 0o644)
}

// ReadPersistedModels loads the last successfully discovered catalog.
func (m *ModelCatalogManager) ReadPersistedModels() ([]Model, int64, bool) {
	data, err := os.ReadFile(modelsPersistPath())
	if err != nil {
		return nil, 0, false
	}
	var parsed struct {
		SavedAt int64   `json:"savedAt"`
		Models  []Model `json:"models"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, 0, false
	}
	if len(parsed.Models) == 0 {
		return nil, 0, false
	}
	return parsed.Models, parsed.SavedAt, true
}

var thinkingLevels = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}

func (m *ModelCatalogManager) GetModels(ompPath string) []Model {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cachedModels != nil && time.Since(m.lastFetch) < m.CacheTTL {
		return m.cachedModels
	}
	if ompPath == "" {
		ompPath = "omp"
	}
	output, runErr := runOmpModels(ompPath, 8*time.Second)
	if runErr == nil {
		var parsed any
		dec := json.NewDecoder(bytes.NewReader(output))
		dec.UseNumber()
		if err := dec.Decode(&parsed); err == nil {
			pruned := m.PruneModels(normalizeJSON(parsed))
			if len(pruned) == 0 {
				runErr = fmt.Errorf("omp models --json returned no models")
			} else {
				m.setCachedLocked(pruned)
				return m.cachedModels
			}
		} else {
			runErr = err
		}
	}
	if m.cachedModels != nil {
		m.warnStaleLocked(fmt.Sprintf("in-memory cached catalog (last live discovery %s)", isoTime(m.lastFetch)))
		return m.cachedModels
	}
	if persisted, savedAt, ok := m.ReadPersistedModels(); ok {
		m.cachedModels = persisted
		m.lastFetch = time.UnixMilli(savedAt)
		m.warnStaleLocked(fmt.Sprintf("persisted catalog from %s (%s)", isoTime(time.UnixMilli(savedAt)), modelsPersistPath()))
		return m.cachedModels
	}
	if m.OnError != nil {
		m.OnError(runErr)
	}
	m.ServingStale = true
	fmt.Fprintf(os.Stderr, "gomp-t3: live model discovery failed (%s) and no previously discovered catalog exists; serving a minimal builtin fallback list that may be outdated.\n", runErr.Error())
	return fallbackModels()
}

// normalizeJSON converts json.Number values to float64 so PruneModels can use
// the same type assertions as decoded JSON.
func normalizeJSON(v any) any {
	switch x := v.(type) {
	case json.Number:
		if f, err := x.Float64(); err == nil {
			return f
		}
		return x.String()
	case []any:
		for i := range x {
			x[i] = normalizeJSON(x[i])
		}
		return x
	case map[string]any:
		for k := range x {
			x[k] = normalizeJSON(x[k])
		}
		return x
	default:
		return v
	}
}

func isoTime(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

func (m *ModelCatalogManager) warnStaleLocked(source string) {
	if m.ServingStale {
		return
	}
	m.ServingStale = true
	fmt.Fprintf(os.Stderr, "gomp-t3: live model discovery failed; serving %s. Model list may be outdated — refresh will retry on the next request.\n", source)
}

// Prewarm warms the catalog cache without blocking the caller.
func (m *ModelCatalogManager) Prewarm(ompPath string) {
	if ompPath == "" {
		ompPath = "omp"
	}
	go func() {
		output, err := runOmpModels(ompPath, 10*time.Second)
		if err != nil {
			return
		}
		var parsed any
		dec := json.NewDecoder(bytes.NewReader(output))
		dec.UseNumber()
		if err := dec.Decode(&parsed); err != nil {
			return
		}
		pruned := m.PruneModels(normalizeJSON(parsed))
		if len(pruned) == 0 {
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.cachedModels == nil {
			m.setCachedLocked(pruned)
		}
	}()
}
