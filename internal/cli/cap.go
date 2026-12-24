package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/rmc8/gomp-t3/internal/frames"
)

// SubagentOverlayPath is the cache path for the per-cap concurrency overlay.
func SubagentOverlayPath(max int) string {
	cacheDir := os.Getenv("XDG_CACHE_HOME")
	if cacheDir == "" {
		home, _ := os.UserHomeDir()
		cacheDir = filepath.Join(home, ".cache")
	}
	return filepath.Join(cacheDir, "omp-t3", fmt.Sprintf("subagent-limits-%d.yml", max))
}

var plainDigits = regexp.MustCompile(`^\d+$`)

// SubagentCapArgs builds the extra omp argv for the opt-in subagent
// concurrency cap. Invalid values warn and inject nothing; an unwritable
// cache degrades to launching without the cap.
func SubagentCapArgs(rawValue string) []string {
	if rawValue == "" {
		return []string{}
	}
	max := int64(-1)
	if plainDigits.MatchString(rawValue) {
		n, err := strconv.ParseInt(rawValue, 10, 64)
		if err == nil && n >= 1 && n <= 9007199254740991 {
			max = n
		}
	}
	if max < 1 {
		shown := sanitizeControl(rawValue)
		fmt.Fprintf(os.Stderr, "[gomp-t3] Ignoring OMPT3_MAX_SUBAGENTS='%s': expected a plain positive integer (e.g. 5).\n", shown)
		return []string{}
	}
	overlayPath := SubagentOverlayPath(int(max))
	if err := os.MkdirAll(filepath.Dir(overlayPath), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "[gomp-t3] OMPT3_MAX_SUBAGENTS=%d ignored: cannot write the config overlay (%s); launching without the cap.\n", max, err.Error())
		return []string{}
	}
	if err := frames.AtomicWriteFile(overlayPath, []byte(fmt.Sprintf("task:\n  maxConcurrency: %d\n", max))); err != nil {
		fmt.Fprintf(os.Stderr, "[gomp-t3] OMPT3_MAX_SUBAGENTS=%d ignored: cannot write the config overlay (%s); launching without the cap.\n", max, err.Error())
		return []string{}
	}
	return []string{"--config", overlayPath}
}

func sanitizeControl(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			b.WriteByte('?')
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
