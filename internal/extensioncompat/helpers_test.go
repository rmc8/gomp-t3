package extensioncompat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func clearPolicyEnv(t *testing.T) {
	t.Helper()
	t.Setenv("OMPT3_SUBAGENT_ALLOWED_MODELS", "")
	t.Setenv("OMPT3_SUBAGENT_DISALLOWED_MODELS", "")
}

func writeT3Extension(t *testing.T, dir string) string {
	t.Helper()
	file := filepath.Join(dir, T3ExtensionBasename)
	source := strings.Join([]string{
		`import { stripFrontmatter } from "@earendil-works/pi-coding-agent";`,
		"export default async function t3McpExtension(pi: ExtensionAPI) {",
		"  " + GetCommandsMarker,
		`  pi.on("input", async (event, ctx) => {`,
		"    const path = command.sourceInfo.path;",
		"  });",
		"}",
	}, "\n")
	if err := os.WriteFile(file, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}
