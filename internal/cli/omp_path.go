package cli

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// ResolveOmpPath resolves the path to the real omp executable.
func ResolveOmpPath() (string, error) {
	if p := os.Getenv("OMP_PATH"); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	name := "which"
	args := []string{"omp"}
	if runtime.GOOS == "win32" {
		name = "where"
	}
	if out, err := exec.Command(name, args...).Output(); err == nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		if len(lines) > 0 {
			resolved := strings.TrimSpace(lines[0])
			if resolved != "" {
				if _, err := os.Stat(resolved); err == nil {
					return resolved, nil
				}
			}
		}
	}
	commonLocations := []string{
		"/home/linuxbrew/.linuxbrew/bin/omp",
		"/opt/homebrew/bin/omp",
		"/usr/local/bin/omp",
		"/usr/bin/omp",
	}
	for _, loc := range commonLocations {
		if _, err := os.Stat(loc); err == nil {
			return loc, nil
		}
	}
	return "", errors.New("Could not locate \"omp\" binary in PATH or standard directories. Please set OMP_PATH environment variable.") //nolint:staticcheck // error text matches the upstream omp-t3 contract
}
