package cli

// DefaultTools is the built-in tool list enabled when delegation enforcement
// is on: omp's host-valid subset minus task (the in-process subagent spawner)
// and ask (an HTML-form dialog T3 cannot render or answer).
var DefaultTools = []string{
	"read", "bash", "edit", "write", "grep", "glob", "lsp", "ast_edit",
	"debug", "eval", "find", "wait", "todo", "web_search",
}

// DelegationPolicy is the system-prompt appendix injected with delegation
// enforcement.
const DelegationPolicy = `## Delegation policy (this session runs inside T3 Code)

In-process subagents are disabled in this session. When the user asks for subagents, delegates, reviewers, or parallel workers — or when a task is large enough to delegate — use the T3 ` + "`delegate_task`" + ` MCP tool.
Each delegation becomes an isolated, openable T3 thread with its own provider scope; results return to this thread automatically.
Do your own quick, direct work (reads, searches, edits, short commands) with your regular tools instead of delegating.
Do not attempt to use an in-process ` + "`task`" + `-style subagent tool: it is intentionally unavailable here.
To ask the user something, end your reply with the question in plain text: the ` + "`ask`" + ` tool is not available in this session.`
