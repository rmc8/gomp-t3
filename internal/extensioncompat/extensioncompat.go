package extensioncompat

import (
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"

	"github.com/rmc8/gomp-t3/internal/frames"
	"github.com/rmc8/gomp-t3/internal/policy"
)

// T3ExtensionBasename is the basename of T3 Code's bundled pi extension.
const T3ExtensionBasename = "pi-t3-mcp-extension.ts"

// MCPClientMarker is the exact statement in T3's extension that the guard
// wraps.
const MCPClientMarker = "const client = createMcpClient(endpoint, token);"

// GetCommandsMarker is the exact statement rewritten so OMP skills expose
// Pi's expected sourceInfo.path.
const GetCommandsMarker = `const commands = pi.getCommands().filter((command) => command.source === "skill");`

func mcpClientReplacement() string {
	return strings.Join([]string{
		policy.PolicyRuntimeSource(),
		MCPClientMarker,
		"const ompt3CallTool = client.callTool.bind(client);",
		"client.callTool = async (name, params, signal) => {",
		"  const reason = ompt3SubagentPolicy.checkTool(name, params);",
		"  if (reason) return { isError: true, content: [{ type: \"text\", text: reason }] };",
		"  return ompt3CallTool(name, params, signal);",
		"};",
	}, "\n")
}

func getCommandsReplacement() string {
	return strings.Join([]string{
		"const commands = pi.getCommands()",
		"    .filter((command) => command.source === \"skill\")",
		"    .map((command) => typeof command.path === \"string\" && command.sourceInfo === undefined",
		"      ? { ...command, sourceInfo: { path: command.path } }",
		"      : command);",
	}, "\n")
}

// DefaultCachePath is the shim-managed adapted extension copy's path.
func DefaultCachePath() string {
	suffix := ""
	if p, err := policy.FromEnv(); err == nil && p.Active {
		suffix = ".policy"
	}
	cacheRoot := os.Getenv("XDG_CACHE_HOME")
	if cacheRoot == "" {
		home, _ := os.UserHomeDir()
		cacheRoot = filepath.Join(home, ".cache")
	}
	return filepath.Join(cacheRoot, "omp-t3", "pi-t3-mcp-extension"+suffix+".compat.ts")
}

// DefaultAgentDBPath is omp's local agent state database.
func DefaultAgentDBPath() string {
	return filepath.Join(frames.OmpAgentDir(), "agent.db")
}

// Exported markers/replacements for tests and parity checks.
func MCPClientReplacement() string   { return mcpClientReplacement() }
func GetCommandsReplacement() string { return getCommandsReplacement() }
