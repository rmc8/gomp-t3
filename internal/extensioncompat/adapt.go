package extensioncompat

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/rmc8/gomp-t3/internal/frames"
	"github.com/rmc8/gomp-t3/internal/policy"
)

// AdaptOptions overrides defaults for AdaptT3ExtensionArgs.
type AdaptOptions struct {
	CachePath string
	Log       func(string)
	Policy    *policy.ModelPolicy
}

// AdaptResult is the adapted argv plus the managed extension copy path.
type AdaptResult struct {
	Args          []string
	ExtensionPath string
}

// AdaptT3ExtensionArgs rewrites T3 extension argv entries to the shim-managed
// adapted copy.
func AdaptT3ExtensionArgs(ompArgs []string, options AdaptOptions) (AdaptResult, error) {
	p := options.Policy
	if p == nil {
		var err error
		p, err = policy.FromEnv()
		if err != nil {
			return AdaptResult{Args: append([]string(nil), ompArgs...)}, err
		}
	}
	cachePath := options.CachePath
	if cachePath == "" {
		cachePath = DefaultCachePath()
	}
	log := options.Log
	if log == nil {
		log = func(message string) {
			fmt.Fprintf(os.Stderr, "[gomp-t3] %s\n", message)
		}
	}
	args := append([]string(nil), ompArgs...)
	extensionPath := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		value := ""
		hasValue := false
		valueIndex := -1
		tokenPrefix := ""
		if arg == "--extension" || arg == "-e" || arg == "--hook" {
			if i+1 < len(args) {
				value = args[i+1]
				hasValue = true
				valueIndex = i + 1
			}
		} else if strings.HasPrefix(arg, "--extension=") || strings.HasPrefix(arg, "--hook=") || strings.HasPrefix(arg, "-e=") {
			eq := strings.Index(arg, "=")
			tokenPrefix = arg[:eq+1]
			value = arg[eq+1:]
			hasValue = true
			valueIndex = i
		}
		if !hasValue || value == "" {
			continue
		}
		if filepath.Base(value) != T3ExtensionBasename {
			continue
		}

		source, err := os.ReadFile(value)
		if err != nil {
			if p.Active {
				return AdaptResult{Args: args}, fmt.Errorf("Cannot enforce subagent model policy: cannot read T3 extension %s: %s", value, err.Error()) //nolint:staticcheck // error text matches the upstream omp-t3 contract
			}
			log(fmt.Sprintf("Cannot read T3 extension %s: %s. Passing it through unadapted.", value, err.Error()))
			continue
		}
		sourceText := string(source)
		adapted := sourceText
		if p.Active {
			clients := strings.Count(sourceText, MCPClientMarker)
			if clients != 1 {
				return AdaptResult{Args: args}, fmt.Errorf("Cannot enforce subagent model policy: T3 MCP client marker found %d times in %s. Update gomp-t3 for this T3 version; refusing an unguarded launch.", clients, value) //nolint:staticcheck // error text matches the upstream omp-t3 contract
			}
			adapted = strings.Replace(adapted, MCPClientMarker, mcpClientReplacement(), 1)
		}
		occurrences := strings.Count(sourceText, GetCommandsMarker)
		if occurrences != 1 {
			log(fmt.Sprintf("T3 extension %s no longer matches the known source (getCommands marker found %d times). $name skill inlining will fail until gomp-t3 is updated.", value, occurrences))
			if !p.Active {
				continue
			}
		} else {
			adapted = strings.Replace(adapted, GetCommandsMarker, getCommandsReplacement(), 1)
		}

		if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err != nil {
			if p.Active {
				return AdaptResult{Args: args}, fmt.Errorf("Cannot enforce subagent model policy: cannot write T3 extension %s: %s", cachePath, err.Error()) //nolint:staticcheck // error text matches the upstream omp-t3 contract
			}
			log(fmt.Sprintf("Cannot write adapted T3 extension copy %s: %s. Passing the original through unadapted.", cachePath, err.Error()))
			continue
		}
		existing, readErr := os.ReadFile(cachePath)
		if readErr != nil || string(existing) != adapted {
			if err := frames.AtomicWriteFile(cachePath, []byte(adapted)); err != nil {
				if p.Active {
					return AdaptResult{Args: args}, fmt.Errorf("Cannot enforce subagent model policy: cannot write T3 extension %s: %s", cachePath, err.Error()) //nolint:staticcheck // error text matches the upstream omp-t3 contract
				}
				log(fmt.Sprintf("Cannot write adapted T3 extension copy %s: %s. Passing the original through unadapted.", cachePath, err.Error()))
				continue
			}
		}
		args[valueIndex] = tokenPrefix + cachePath
		extensionPath = cachePath
	}
	return AdaptResult{Args: args, ExtensionPath: extensionPath}, nil
}
