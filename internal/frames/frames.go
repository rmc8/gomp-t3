package frames

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// JSONString renders v the way JSON.stringify does for the scalar values
// frame probes use. HTML characters are not escaped.
func JSONString(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return ""
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

// FrameHas reports whether line carries `"field":<value>` in either JSON
// spacing. It is a cheap pre-filter only: a consumer confirms a frame by
// parsing it before consuming it.
func FrameHas(line, field string, value any) bool {
	jsonValue := JSONString(value)
	compact := `"` + field + `":` + jsonValue
	spaced := `"` + field + `": ` + jsonValue
	return strings.Contains(line, compact) || strings.Contains(line, spaced)
}

var idFallback = regexp.MustCompile(`"id"\s*:\s*("([^"]+)"|(\d+))`)

// RequestIDOf returns the request id of a JSON line with its original JSON
// type (string or number). present is false when the line has none.
func RequestIDOf(line string) (value any, present bool) {
	dec := json.NewDecoder(strings.NewReader(line))
	dec.UseNumber()
	var parsed any
	if err := dec.Decode(&parsed); err == nil {
		if obj, ok := parsed.(map[string]any); ok {
			if id, ok := obj["id"]; ok {
				return normalizeNumber(id), id != nil
			}
			return nil, false
		}
		return nil, false
	}
	m := idFallback.FindStringSubmatch(line)
	if m == nil {
		return nil, false
	}
	if m[2] != "" {
		return m[2], true
	}
	n, err := strconv.ParseInt(m[3], 10, 64)
	if err != nil {
		f, ferr := strconv.ParseFloat(m[3], 64)
		if ferr != nil {
			return nil, false
		}
		return f, true
	}
	return n, true
}

func normalizeNumber(v any) any {
	if n, ok := v.(json.Number); ok {
		if i, err := strconv.ParseInt(n.String(), 10, 64); err == nil {
			return i
		}
		if f, err := strconv.ParseFloat(n.String(), 64); err == nil {
			return f
		}
		return n.String()
	}
	return v
}

// MarshalID renders a request id as raw JSON, preserving string vs number.
func MarshalID(id any) json.RawMessage {
	switch v := id.(type) {
	case nil:
		return json.RawMessage("null")
	case string:
		b, _ := json.Marshal(v)
		return b
	case int:
		b, _ := json.Marshal(v)
		return b
	case int64:
		b, _ := json.Marshal(v)
		return b
	case float64:
		b, _ := json.Marshal(v)
		return b
	default:
		b, _ := json.Marshal(v)
		return b
	}
}

// StripProviderPrefix drops a leading `provider/` from a model id, however
// often it repeats.
func StripProviderPrefix(id, provider string) string {
	prefix := provider + "/"
	for strings.HasPrefix(id, prefix) && len(id) > len(prefix) {
		id = id[len(prefix):]
	}
	return id
}

// AtomicWriteFile writes data to file through a temp file and a rename, so a
// concurrent reader never sees a torn file.
func AtomicWriteFile(file string, data []byte) error {
	random := make([]byte, 4)
	if _, err := rand.Read(random); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%d.%s.tmp", file, os.Getpid(), hex.EncodeToString(random))
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, file); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// OmpAgentDir is omp's agent directory: an inherited PI_CODING_AGENT_DIR,
// else ~/.omp/agent, always absolute.
func OmpAgentDir() string {
	dir := os.Getenv("PI_CODING_AGENT_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = ""
		}
		dir = filepath.Join(home, ".omp", "agent")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return dir
	}
	return abs
}
