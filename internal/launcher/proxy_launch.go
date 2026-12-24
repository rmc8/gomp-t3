package launcher

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/rmc8/gomp-t3/internal/cli"
	"github.com/rmc8/gomp-t3/internal/extensioncompat"
	"github.com/rmc8/gomp-t3/internal/policy"
	"github.com/rmc8/gomp-t3/internal/proxy"
)

func runProxy(parsed cli.Parsed) int {
	ompArgs := parsed.OmpArgs
	if len(ompArgs) == 0 {
		ompArgs = []string{"--mode", "rpc-ui"}
	}
	policyActive := false
	if p, err := policy.FromEnv(); err == nil && p.Active {
		policyActive = true
	}
	launch := func(args []string) int {
		adapted, err := extensioncompat.AdaptT3ExtensionArgs(args, extensioncompat.AdaptOptions{})
		if err != nil {
			if policyActive {
				fmt.Fprintf(os.Stderr, "[gomp-t3] Launch refused: %s\n", err.Error())
				return 1
			}
			fmt.Fprintf(os.Stderr, "[gomp-t3] Extension adaptation failed (%s); launching without it.\n", err.Error())
			return proxy.SpawnAndProxy(args, proxy.SpawnOptions{})
		}
		return proxy.SpawnAndProxy(adapted.Args, proxy.SpawnOptions{T3ExtensionPath: adapted.ExtensionPath})
	}

	if !parsed.Delegation.InjectedTools {
		return launch(ompArgs)
	}

	ompPath, err := cli.ResolveOmpPath()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[gomp-t3] Delegation validation failed: %s. Launching with the original user arguments.\n", err.Error())
		return launch(parsed.Delegation.FallbackArgs)
	}
	args := append([]string(nil), ompArgs...)
	reason := "tool validation did not converge"
	for range 5 {
		probeErr := probeTools(ompPath, args)
		if probeErr == nil {
			return launch(args)
		}
		reason = probeErr.Error()
		match := unknownToolsRe.FindStringSubmatch(reason)
		if match == nil {
			break
		}
		rejected := strings.Split(match[1], ",")
		for i := range rejected {
			rejected[i] = strings.TrimSuffix(strings.TrimSpace(rejected[i]), ".")
		}
		idx := -1
		for i := range args {
			if args[i] == "--tools" && i+1 < len(args) {
				idx = i
				break
			}
		}
		if idx == -1 {
			break
		}
		current := strings.Split(args[idx+1], ",")
		kept := make([]string, 0, len(current))
		for _, name := range current {
			skip := false
			for _, r := range rejected {
				if name == r {
					skip = true
					break
				}
			}
			if !skip {
				kept = append(kept, name)
			}
		}
		if len(kept) == 0 || len(kept) == len(current) {
			break
		}
		args[idx+1] = strings.Join(kept, ",")
	}
	shown := firstLine(reason)
	shown = sanitizeQuestion(shown)
	fmt.Fprintf(os.Stderr, "[gomp-t3] Delegation enforcement degraded: %s. Launching with stock tooling and the original user arguments.\n", shown)
	return launch(parsed.Delegation.FallbackArgs)
}

var unknownToolsRe = regexp.MustCompile(`(?:Unknown tools? in --tools|unavailable in this session): ([^\n]+)`)

func firstLine(s string) string {
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		return s[:idx]
	}
	return s
}

func sanitizeQuestion(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return '?'
		}
		return r
	}, s)
}

// probeTools waits up to five seconds for omp's ready frame.
