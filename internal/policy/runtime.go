package policy

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/rmc8/gomp-t3/internal/frames"
)

//go:embed runtime.js.txt
var policyFunctionSource string

// PolicyRuntimeSource is the JavaScript runtime embedded into the TS guard
// extensions omp loads.
func PolicyRuntimeSource() string {
	src := strings.TrimRight(policyFunctionSource, "\n")
	return "const ompt3SubagentPolicy = (" + src + ")(process.env);"
}

// SubagentPolicyArgs writes the content-addressed policy extension and
// returns the omp argv items that load it.
func SubagentPolicyArgs(p *ModelPolicy) ([]string, error) {
	if !p.Active {
		return []string{}, nil
	}
	source := strings.Join([]string{
		PolicyRuntimeSource(),
		"export default function ompT3SubagentPolicy(pi) {",
		`  pi.on("tool_call", (event) => {`,
		"    const reason = ompt3SubagentPolicy.checkTool(event.toolName, event.input);",
		"    if (reason) return { block: true, reason };",
		"  });",
		"}",
	}, "\n")
	sum := sha256.Sum256([]byte(source))
	hash := hex.EncodeToString(sum[:])[:16]
	cacheDir := os.Getenv("XDG_CACHE_HOME")
	if cacheDir == "" {
		home, _ := os.UserHomeDir()
		cacheDir = filepath.Join(home, ".cache")
	}
	file := filepath.Join(cacheDir, "omp-t3", "subagent-policy-"+hash+".ts")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return nil, err
	}
	existing, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) || (err == nil && string(existing) != source) {
		if err := frames.AtomicWriteFile(file, []byte(source)); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	return []string{"--extension", file}, nil
}
