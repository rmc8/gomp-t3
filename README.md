<p align="center">
  <img src="assets/gomp-t3.svg" alt="gomp-t3 logo" width="96" height="96">
</p>

# gomp-t3

Go rewrite of `omp-t3`: an out-of-process stdio RPC translator that lets
[T3 Code](https://github.com/pingdotgg/t3code) run Oh My Pi (`omp`) through its
Pi provider without modifying either side.

It sits between T3 Code and `omp` and translates the framing T3 expects:

- Rewrites `--mode rpc` to `--mode rpc-ui` so approval dialogs reach T3.
- Translates `session_settled` to `agent_settled` (including `pendingMessageCount`)
  and mirrors omp's hold-open behavior for background work and subagents.
- Maps compaction frames, synthesizes manual `/compact` cards, and suppresses
  skipped auto-compaction attempts.
- Intercepts `get_available_models`, prunes the catalog under T3's 1 MiB frame
  limit, and persists a last-known-good catalog with a stale fallback.
- Serves `get_commands` from omp's live catalog, renders local command output,
  and adapts T3's bundled `pi-t3-mcp-extension.ts` for omp.
- Renders native `task` subagents as plain tool cards with live status lines.
- Enforces the subagent model policy (default: GLM 5.3 Flash, Gemini 3.8 Flash,
  DeepSeek V4.1 Flash) through an embedded omp extension and the adapted T3
  bridge.
- Passes approvals, usage, diffs, token deltas and unknown frames through
  byte-identically, and exits when T3 closes stdin.

## Build & test

Go 1.24 or newer is required. macOS and Linux are supported; Windows is not yet
supported (process-group signal handling is Unix-specific).

```bash
go build -o gomp-t3 ./cmd/gomp-t3
go test ./...
golangci-lint run ./...
```

The only runtime executable needed is `omp` on `PATH` (or `OMP_PATH`).
Releases are built by GitHub Actions when a `v*` tag is pushed. The workflow
runs CI, cross-compiles `darwin`/`linux` on `arm64`/`amd64`, and publishes
`.tar.gz` archives plus `checksums.txt` to the GitHub Release. `-ldflags` can
override the shim version:

```bash
go build -ldflags "-X github.com/rmc8/gomp-t3/internal/version.Version=1.8.0" -o gomp-t3 ./cmd/gomp-t3
```

Homebrew is the primary install channel:

```bash
brew install rmc8/gomp-t3/gomp-t3
```

The formula lives in the `rmc8/homebrew-gomp-t3` tap and is updated to the
latest GitHub Release by the tap's scheduled workflow. The `update` command
reports `brew upgrade rmc8/gomp-t3/gomp-t3` when installed via Homebrew.

## Setup in T3 Code

1. Open **Settings** -> **Providers** -> **Pi**.
2. Set **Binary Path** to the absolute path from `which gomp-t3` (for example `/opt/homebrew/bin/gomp-t3`).
3. Leave **Arguments** blank. The shim defaults to `--mode rpc-ui`.
4. Click **Refresh** to populate models, then send a message.

Verify the environment with:

```bash
gomp-t3 --check
```

## CLI

| Command | Behavior |
|---|---|
| `gomp-t3 --version` | Prints the Pi base version on line 1 and the full shim identity on line 2. |
| `gomp-t3 --check` | Checks `omp`, model discovery, session symlink, launch shapes and the RPC contract. |
| `gomp-t3 --setup-symlink` | Links `~/.pi/agent/sessions` to omp's sessions directory for T3's usage view. |
| `gomp-t3 --help` | Usage and T3 Code setup guide. |
| `gomp-t3 update [--self] [--yes]` | Reports the install channel and update command; `--yes` runs the Homebrew update. |

Other flags are forwarded to `omp` (for example `--session`, `--fork`,
`--hide-thinking`, `--tools`). `--offline` is dropped because T3 uses Pi's
meaning while omp gives the flag a different meaning.

## Environment

The `OMPT3_*` variable names are kept from omp-t3 for compatibility.

- `OMPT3_DELEGATE_TASKS=0` — restore stock omp tools; default removes native
  `task` and routes delegation through T3's `delegate_task`.
- `OMPT3_MAX_SUBAGENTS=<N>` — write omp's `task.maxConcurrency` overlay and
  inject `--config` for opt-in native concurrency caps.
- `OMPT3_SUBAGENT_ALLOWED_MODELS` / `OMPT3_SUBAGENT_DISALLOWED_MODELS` —
  comma-separated model IDs or `*` patterns; deny rules win. Empty values clear
  each list; clear both to disable the model policy.
- `OMPT3_ISSUES=0` — keep drift banners/notices but stop filing GitHub issues.
- `PI_CODING_AGENT_DIR` — omp's agent directory (default `~/.omp/agent`).
- `OMP_PATH` — explicit path to the `omp` binary.

The shim shares omp-t3's cache and state locations (`~/.cache/omp-t3`,
`~/.local/state/omp-t3`) so existing catalogs, adapted extensions and contract
ledgers carry over.
