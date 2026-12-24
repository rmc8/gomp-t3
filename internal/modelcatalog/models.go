package modelcatalog

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"time"

	"github.com/rmc8/gomp-t3/internal/frames"
)

// PruneModels converts raw omp model entries into safe ModelInfo objects.
func (m *ModelCatalogManager) PruneModels(rawInput any) []Model {
	var list []any
	switch v := rawInput.(type) {
	case []any:
		list = v
	case map[string]any:
		if models, ok := v["models"].([]any); ok {
			list = models
		}
	default:
		return []Model{}
	}
	out := make([]Model, 0, len(list))
	for _, raw := range list {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		provider := "omp"
		if p, ok := item["provider"].(string); ok && p != "" {
			provider = p
		}
		idSource := ""
		if s, ok := item["id"].(string); ok && s != "" {
			idSource = s
		} else if s, ok := item["selector"].(string); ok && s != "" {
			idSource = s
		}
		id := frames.StripProviderPrefix(idSource, provider)
		name := id
		if s, ok := item["name"].(string); ok && s != "" {
			name = s
		}
		entry := Model{ID: id, Name: name, Provider: provider}
		if n, ok := item["contextWindow"].(float64); ok {
			entry.ContextWindow = &n
		}
		if n, ok := item["maxTokens"].(float64); ok {
			entry.MaxTokens = &n
		}
		if v, ok := item["reasoning"]; ok {
			b := truthy(v)
			entry.Reasoning = &b
		}
		if levels, ok := item["thinking"].([]any); ok {
			has := map[string]bool{}
			for _, level := range levels {
				if s, ok := level.(string); ok {
					has[s] = true
				}
			}
			tlm := make(map[string]*string, len(thinkingLevels))
			for _, level := range thinkingLevels {
				if has[level] {
					l := level
					tlm[level] = &l
				} else {
					tlm[level] = nil
				}
			}
			entry.ThinkingLevelMap = tlm
		} else if t, ok := item["thinking"].(bool); ok && t {
			low, medium, high := "low", "medium", "high"
			entry.ThinkingLevelMap = map[string]*string{
				"off": nil, "minimal": nil, "low": &low, "medium": &medium, "high": &high,
			}
		}
		out = append(out, entry)
	}
	return out
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	default:
		return true
	}
}

var fallbackLadder = func() map[string]*string {
	low, medium, high := "low", "medium", "high"
	return map[string]*string{
		"off": nil, "minimal": nil, "low": &low, "medium": &medium, "high": &high,
	}
}()

func fallbackModels() []Model {
	yes := true
	return []Model{
		{ID: "glm-5.3-flash", Name: "GLM 5.3 Flash", Provider: "zai", Reasoning: &yes, ThinkingLevelMap: fallbackLadder},
		{ID: "claude-3-5-sonnet-20241022", Name: "Claude 3.5 Sonnet", Provider: "anthropic", Reasoning: &yes, ThinkingLevelMap: fallbackLadder},
	}
}

// runOmpModels runs `omp models --json` with the Node implementation's time
// and buffer bounds.
func runOmpModels(ompPath string, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, ompPath, "models", "--json")
	var stdout limitedBuffer
	stdout.limit = 10 * 1024 * 1024
	cmd.Stdout = &stdout
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("Command timed out after %dms", timeout.Milliseconds()) //nolint:staticcheck // error text matches the upstream omp-t3 contract
		}
		return nil, fmt.Errorf("Command failed: %s", err.Error()) //nolint:staticcheck // error text matches the upstream omp-t3 contract
	}
	return stdout.Bytes(), nil
}

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.limit {
		return 0, fmt.Errorf("stdout maxBuffer length exceeded")
	}
	return b.buf.Write(p)
}

func (b *limitedBuffer) Bytes() []byte { return b.buf.Bytes() }
