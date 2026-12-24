package launcher

const helpText = `
gomp-t3 - Out-of-process stdio RPC translator bridging T3 Code and Oh My Pi

Usage:
  gomp-t3 [flags...]

T3 Code Setup:
  1. Open T3 Code -> Settings -> Providers -> Pi
  2. Set "Binary Path" to: gomp-t3 (or absolute path from "which gomp-t3")
  3. Leave Arguments empty
  4. Click Refresh to discover models and start chatting!

Commands & Flags:
  update [--self]    Self-update: reports the detected install channel and the
                     exact update command; add --yes to actually run it
  --check            Verify omp, model discovery, T3's launch shapes, the RPC
                     contract, and symlinks
  --setup-symlink    Create ~/.pi/agent/sessions symlink for T3 Usage Dashboard
  --version, -v      Show version information
  --help, -h         Show this help message

Environment:
  OMPT3_DELEGATE_TASKS=0   Restore stock OMP tools. By default native task is
                           disabled and delegation uses T3 delegate_task.
  OMPT3_MAX_SUBAGENTS=<N>  Cap concurrent subagents at N: the shim injects
                           omp's task.maxConcurrency overlay (excess spawns
                           queue; the lead agent is told the limit). Unset or
                           invalid = no change to the launch.
  OMPT3_SUBAGENT_ALLOWED_MODELS     Comma-separated model IDs or * patterns.
                                    Defaults: glm-5.3-flash, gemini-3.8-flash,
                                    deepseek-v4.1-flash.
  OMPT3_SUBAGENT_DISALLOWED_MODELS  Deny rules win. Defaults: gpt-*sol*,
                                    *opus*, glm-5.3, glm-5.3:*.
  Empty values clear each list. Set BOTH lists empty to disable the model
  policy. Otherwise target.model is required and native task is blocked.
  OMPT3_ISSUES=0           Keep the drift banner and the in-thread notice but
                           stop filing GitHub issues.
  PI_CODING_AGENT_DIR      omp's agent directory. Defaults to ~/.omp/agent; the
                           session link and the --check ledger follow it.

Explicit --tools lists override tool-list injection. Model restrictions remain active.
A --no-tools session gets no policy extension, tool list, or prompt appendix. --no-tools
together with task in --tools is refused while the model policy is on.
The default tool list omits ask, whose dialog T3 Code cannot show. An explicit
--tools list that names ask restores it.
Other flags (e.g. --session, --fork, --hide-thinking) are forwarded to omp.
When --mode rpc is received from T3 Code, it is automatically rewritten to --mode rpc-ui.
`

// Run executes the CLI and returns the process exit code.
