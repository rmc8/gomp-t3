package symlink

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/rmc8/gomp-t3/internal/frames"
)

// Result is the outcome of ensuring the session link.
type Result struct {
	Success bool
	Message string
}

// SetupSessionSymlink ensures ~/.pi/agent/sessions links to the omp agent
// dir's sessions directory so T3 Code's usage scraper can discover history.
func SetupSessionSymlink(silent bool) Result {
	home, _ := os.UserHomeDir()
	ompSessionsDir := filepath.Join(frames.OmpAgentDir(), "sessions")
	piAgentDir := filepath.Join(home, ".pi", "agent")
	piSessionsLink := filepath.Join(piAgentDir, "sessions")

	if err := os.MkdirAll(ompSessionsDir, 0o755); err != nil {
		msg := fmt.Sprintf("Failed to create session symlink: %s", err.Error())
		if !silent {
			fmt.Fprintln(os.Stderr, msg)
		}
		return Result{false, msg}
	}
	if err := os.MkdirAll(piAgentDir, 0o755); err != nil {
		msg := fmt.Sprintf("Failed to create session symlink: %s", err.Error())
		if !silent {
			fmt.Fprintln(os.Stderr, msg)
		}
		return Result{false, msg}
	}

	if _, err := os.Stat(piSessionsLink); err == nil {
		if info, lerr := os.Lstat(piSessionsLink); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
			if target, rerr := os.Readlink(piSessionsLink); rerr == nil {
				resolved := target
				if !filepath.IsAbs(resolved) {
					resolved = filepath.Join(piAgentDir, resolved)
				}
				if target == ompSessionsDir || filepath.Clean(resolved) == filepath.Clean(ompSessionsDir) {
					msg := fmt.Sprintf("Symlink already active: %s -> %s", piSessionsLink, ompSessionsDir)
					if !silent {
						fmt.Println(msg)
					}
					return Result{true, msg}
				}
			}
		}
		msg := fmt.Sprintf("Existing path at %s is not pointing to %s. Skipping overwrite.", piSessionsLink, ompSessionsDir)
		if !silent {
			fmt.Fprintln(os.Stderr, msg)
		}
		return Result{false, msg}
	}

	if err := os.Symlink(ompSessionsDir, piSessionsLink); err != nil {
		msg := fmt.Sprintf("Failed to create session symlink: %s", err.Error())
		if !silent {
			fmt.Fprintln(os.Stderr, msg)
		}
		return Result{false, msg}
	}
	msg := fmt.Sprintf("Successfully created symlink: %s -> %s", piSessionsLink, ompSessionsDir)
	if !silent {
		fmt.Println(msg)
	}
	return Result{true, msg}
}
