package cli

import (
	"os"
	"testing"
)

func unsetEnv(t *testing.T, name string) {
	t.Helper()
	old, had := os.LookupEnv(name)
	_ = os.Unsetenv(name)
	t.Cleanup(func() {
		if had {
			_ = os.Setenv(name, old)
		} else {
			_ = os.Unsetenv(name)
		}
	})
}

func cleanEnv(t *testing.T) {
	t.Helper()
	t.Setenv("OMPT3_DELEGATE_TASKS", "0")
	t.Setenv("OMPT3_SUBAGENT_ALLOWED_MODELS", "")
	t.Setenv("OMPT3_SUBAGENT_DISALLOWED_MODELS", "")
	t.Setenv("OMPT3_MAX_SUBAGENTS", "")
}
