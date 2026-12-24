package updater

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// BrewPrefixes are Homebrew's standard prefixes.
var BrewPrefixes = []string{
	"/opt/homebrew",
	"/home/linuxbrew/.linuxbrew",
}

// InstallInfo describes how this gomp-t3 install is managed.
type InstallInfo struct {
	Channel  string
	Realpath string
}

// DetectOptions overrides the inspected executable path (mainly for tests).
type DetectOptions struct {
	ExecPath string
}

// DetectInstallChannel detects whether this install is Homebrew-managed or a
// bare checkout.
func DetectInstallChannel(options DetectOptions) InstallInfo {
	inspect := options.ExecPath
	if inspect == "" {
		if len(os.Args) > 1 {
			inspect = os.Args[1]
		}
	}
	real := inspect
	if resolved, err := filepath.EvalSymlinks(inspect); err == nil && inspect != "" {
		real = resolved
	}
	trimTrailing := func(p string) string {
		return strings.TrimRight(p, string(os.PathSeparator))
	}
	resolveRoot := func(p string) string {
		if resolved, err := filepath.EvalSymlinks(p); err == nil {
			return resolved
		}
		return p
	}
	isUnder := func(real, prefix string) bool {
		return prefix != "" && (real == prefix || strings.HasPrefix(real, prefix+string(os.PathSeparator)))
	}
	var prefixes []string
	if envPrefix := os.Getenv("HOMEBREW_PREFIX"); envPrefix != "" {
		prefixes = append(prefixes, envPrefix)
	}
	prefixes = append(prefixes, BrewPrefixes...)
	for _, prefix := range prefixes {
		if isUnder(real, trimTrailing(resolveRoot(trimTrailing(prefix)))) {
			return InstallInfo{Channel: "homebrew", Realpath: real}
		}
	}
	return InstallInfo{Channel: "checkout", Realpath: real}
}

// ChannelUpdateCommand is the manual update command per channel.
func ChannelUpdateCommand(channel string) string {
	switch channel {
	case "homebrew":
		return "brew upgrade rmc8/gomp-t3/gomp-t3"
	default:
		return "git -C <checkout> pull && go build ./cmd/gomp-t3"
	}
}

// UpdateOptions controls UpdateSelf.
type UpdateOptions struct {
	Run      bool
	ExecPath string
	// Spawn runs one command and returns its exit code. Default inherits the
	// process stdio so the package manager's output reaches the user.
	Spawn func(name string, args []string) (int, error)
}

// UpdateResult carries the lines to print and the exit code.
type UpdateResult struct {
	Lines    []string
	ExitCode int
	Ran      bool
	Channel  string
}

// UpdateSelf runs the self-update flow.
func UpdateSelf(options UpdateOptions) UpdateResult {
	info := DetectInstallChannel(DetectOptions{ExecPath: options.ExecPath})
	command := ChannelUpdateCommand(info.Channel)
	lines := []string{
		fmt.Sprintf("gomp-t3 self-update (install channel: %s)", info.Channel),
		fmt.Sprintf("Install path: %s", info.Realpath),
	}

	if info.Channel == "checkout" {
		lines = append(lines,
			"This checkout is not managed by a package manager; update it manually:",
			"  "+command,
			"Nothing was changed.",
		)
		return UpdateResult{Lines: lines, ExitCode: 0, Ran: false, Channel: info.Channel}
	}

	if !options.Run {
		lines = append(lines,
			fmt.Sprintf("This is a safe no-op. To update the package, run: %s", command),
			"Nothing was changed.",
		)
		return UpdateResult{Lines: lines, ExitCode: 0, Ran: false, Channel: info.Channel}
	}

	parts := strings.Fields(command)
	if len(parts) == 0 {
		return UpdateResult{Lines: lines, ExitCode: 1, Ran: false, Channel: info.Channel}
	}
	cmdName, args := parts[0], parts[1:]
	spawn := options.Spawn
	if spawn == nil {
		spawn = func(name string, args []string) (int, error) {
			cmd := exec.Command(name, args...)
			cmd.Stdin = os.Stdin
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			err := cmd.Run()
			if err == nil {
				return 0, nil
			}
			if exitErr, ok := err.(*exec.ExitError); ok {
				return exitErr.ExitCode(), nil
			}
			return 1, err
		}
	}
	exitCode, err := spawn(cmdName, args)
	if err != nil {
		lines = append(lines, fmt.Sprintf("Could not run %s (%s); update manually with: %s", command, err.Error(), command))
		return UpdateResult{Lines: lines, ExitCode: 1, Ran: false, Channel: info.Channel}
	}
	if exitCode == 0 {
		lines = append(lines, fmt.Sprintf("Updated via %s.", cmdName))
		return UpdateResult{Lines: lines, ExitCode: 0, Ran: true, Channel: info.Channel}
	}
	lines = append(lines, fmt.Sprintf("%s exited %d; update manually with: %s", cmdName, exitCode, command))
	return UpdateResult{Lines: lines, ExitCode: exitCode, Ran: true, Channel: info.Channel}
}
