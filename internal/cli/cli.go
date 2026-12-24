package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/rmc8/gomp-t3/internal/policy"
)

// UpdateOptions carries the update subcommand flags.
type UpdateOptions struct {
	Self bool
	Yes  bool
}

// Delegation carries the delegation-enforcement state of one parse.
type Delegation struct {
	InjectedTools bool
	FallbackArgs  []string
}

// Parsed is the result of translating one argv slice.
type Parsed struct {
	Action     string
	OmpArgs    []string
	Options    UpdateOptions
	Delegation Delegation
}

func isNoToolsFlag(arg string) bool {
	switch arg {
	case "--no-tools", "--no-tools=true", "-nt", "-nt=true",
		"--no-builtin-tools", "--no-builtin-tools=true", "-nbt", "-nbt=true":
		return true
	}
	return false
}

func appendSystemPrompt(args *[]string, text string) {
	if text == "" {
		return
	}
	found := false
	for i := 0; i < len(*args); i++ {
		arg := (*args)[i]
		if arg == "--append-system-prompt" {
			if i+1 < len(*args) {
				(*args)[i+1] = (*args)[i+1] + "\n\n" + text
			} else {
				(*args)[i+1] = "\n\n" // unreachable for a well-formed argv
			}
			i++
			found = true
		} else if strings.HasPrefix(arg, "--append-system-prompt=") {
			(*args)[i] = arg + "\n\n" + text
			found = true
		}
	}
	if !found {
		*args = append(*args, "--append-system-prompt", text)
	}
}

// ParseArgs parses incoming CLI arguments and translates them for OMP.
func ParseArgs(argv []string) (Parsed, error) {
	if len(argv) > 0 && argv[0] == "update" {
		opts := UpdateOptions{}
		for _, a := range argv {
			if a == "--self" {
				opts.Self = true
			}
			if a == "--yes" {
				opts.Yes = true
			}
		}
		return Parsed{Action: "update", Options: opts}, nil
	}

	var helperFlags []string
	for _, arg := range argv {
		if arg == "--version" || arg == "-v" || arg == "--help" || arg == "-h" ||
			arg == "--check" || arg == "--setup-symlink" {
			helperFlags = append(helperFlags, arg)
		}
	}
	if len(helperFlags) > 0 && len(helperFlags) != len(argv) {
		return Parsed{}, fmt.Errorf("%s cannot be combined with other arguments; run gomp-t3 %s on its own", helperFlags[0], helperFlags[0])
	}

	if len(argv) == 1 || len(argv) == 2 {
		has := func(flag string) bool {
			for _, a := range argv {
				if a == flag {
					return true
				}
			}
			return false
		}
		if has("--version") || has("-v") {
			return Parsed{Action: "version"}, nil
		}
		if has("--help") || has("-h") {
			return Parsed{Action: "help"}, nil
		}
		if has("--check") {
			return Parsed{Action: "check"}, nil
		}
		if has("--setup-symlink") {
			return Parsed{Action: "setup-symlink"}, nil
		}
	}

	rewritten := make([]string, 0, len(argv)+8)
	modeFound := false
	toolsFound := false
	noTools := false
	toolsListHasTask := false

	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		switch {
		case arg == "--mode":
			modeFound = true
			i++ // skip next arg
			rewritten = append(rewritten, "--mode", "rpc-ui")
		case strings.HasPrefix(arg, "--mode="):
			modeFound = true
			rewritten = append(rewritten, "--mode=rpc-ui")
		case arg == "--tools" || arg == "-t" || strings.HasPrefix(arg, "--tools=") || strings.HasPrefix(arg, "-t="):
			toolsFound = true
			separate := arg == "--tools" || arg == "-t"
			var listValue string
			if separate && i+1 < len(argv) {
				listValue = argv[i+1]
			} else if !separate {
				if eq := strings.Index(arg, "="); eq >= 0 {
					listValue = arg[eq+1:]
				}
			}
			for _, name := range strings.Split(listValue, ",") {
				if strings.TrimSpace(name) == "task" {
					toolsListHasTask = true
				}
			}
			rewritten = append(rewritten, arg)
			if separate && i+1 < len(argv) {
				i++
				rewritten = append(rewritten, argv[i])
			}
		case arg == "--exclude-tools" || arg == "-xt" || strings.HasPrefix(arg, "--exclude-tools=") || strings.HasPrefix(arg, "-xt="):
			toolsFound = true
			rewritten = append(rewritten, arg)
			if (arg == "--exclude-tools" || arg == "-xt") && i+1 < len(argv) {
				i++
				rewritten = append(rewritten, argv[i])
			}
		case arg == "--append-system-prompt" || strings.HasPrefix(arg, "--append-system-prompt="):
			if arg == "--append-system-prompt" {
				rewritten = append(rewritten, arg)
				if i+1 < len(argv) {
					i++
					rewritten = append(rewritten, argv[i])
				}
			} else {
				rewritten = append(rewritten, arg)
			}
		case arg == "--offline":
			// Dropped: omp's --offline means something else and T3 uses Pi's
			// no-provider-connections meaning on discovery probes.
		default:
			if isNoToolsFlag(arg) {
				noTools = true
			}
			rewritten = append(rewritten, arg)
		}
	}

	if !modeFound {
		rewritten = append([]string{"--mode", "rpc-ui"}, rewritten...)
	}

	modelPolicy, err := policy.FromEnv()
	if err != nil {
		return Parsed{}, err
	}
	if noTools && modelPolicy.Active && toolsListHasTask {
		return Parsed{}, errors.New("--no-tools cannot enforce the subagent model policy: omp forbids --extension in a --no-tools session, so the native task tool cannot be guarded. Remove `task` from --tools or drop --no-tools.") //nolint:staticcheck // error text matches the upstream omp-t3 contract
	}
	if !noTools {
		appendSystemPrompt(&rewritten, modelPolicy.Prompt)
		policyArgs, err := policy.SubagentPolicyArgs(modelPolicy)
		if err != nil {
			return Parsed{}, err
		}
		rewritten = append(rewritten, policyArgs...)
	}
	fallbackArgs := append([]string(nil), rewritten...)
	injectedTools := !noTools && os.Getenv("OMPT3_DELEGATE_TASKS") != "0" && !toolsFound
	if injectedTools {
		rewritten = append(rewritten, "--tools", strings.Join(DefaultTools, ","))
		appendSystemPrompt(&rewritten, DelegationPolicy)
	}

	capArgs := SubagentCapArgs(os.Getenv("OMPT3_MAX_SUBAGENTS"))
	rewritten = append(rewritten, capArgs...)
	fallbackArgs = append(fallbackArgs, capArgs...)

	return Parsed{
		Action:  "proxy",
		OmpArgs: rewritten,
		Delegation: Delegation{
			InjectedTools: injectedTools,
			FallbackArgs:  fallbackArgs,
		},
	}, nil
}
