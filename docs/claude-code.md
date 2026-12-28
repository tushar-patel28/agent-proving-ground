# Constrained Claude Code integration (APG tools)

For the default native-container runner, see [Native Claude Code](native-claude-code.md).
This page describes the optional constrained MCP adapter.

APG can also run the installed host Claude Code CLI as an external agent:

```sh
go build -o bin/apg ./cmd/apg
./bin/apg run 001 --agent claude-code --claude-mode apg-tools --claude-auth login
```

Start Docker Desktop and prepare the existing APG kind cluster/image using the
README setup first. Tested with Claude Code 2.1.347 on macOS arm64. Older versions
may not support all launch flags. No additional Go dependencies are required.

## Authentication

- `--claude-auth login` (default): use Claude Code's existing login, including a
  university Enterprise seat. APG removes API-key and provider environment
  overrides from the child process. It does not extract, copy, or store the login.
  Run `claude auth login` yourself if no login is available.
- `--claude-auth api-key`: explicitly use `ANTHROPIC_API_KEY` from the environment.
  This launches Claude Code in bare mode. API usage is separately billed; a
  subscription seat does not supply API credit. Never put the key in this repo.

Both paths use the default Claude configuration location; custom
`CLAUDE_CONFIG_DIR`, OAuth-token environment auth, and third-party API gateways
are not supported by this first adapter. Organization-managed configuration still
applies. `--settings` and CLI flags cannot override administrator policy.

Examples:

```sh
# Existing university login; keep Claude Code's default model.
./bin/apg run 001 --agent claude-code --claude-mode apg-tools

# Explicit model selection and estimated cost limit.
./bin/apg run 001 --agent claude-code --claude-mode apg-tools --claude-model sonnet --claude-max-cost 0.50

# Uses a key already exported in your environment, not the university login.
./bin/apg run 001 --agent claude-code --claude-mode apg-tools --claude-auth api-key

./bin/apg show <run-id>
```

## What runs where

Claude Code runs on the host in a fresh temporary directory. It owns the model
conversation, tool selection, and context management. Its built-in tools are
removed. APG supplies only `read_file`, `write_file`, and `run_command`, limited
further by the task's allowed tools, through a loopback MCP HTTP bridge. That
bridge has a random per-run bearer token and serializes actions. APG checks the
CLI's advertised tool inventory and rejects missing or unexpected tools.

Task code and commands execute in the existing network-restricted kind pod.
APG's policy checks each call, runs independent checks after workspace changes,
and runs the final check when needed. The host's credentials never enter the pod.
A CLI `success` result does not determine PASS. Only APG's checker does.

This is Claude Code operating through APG's constrained tool surface, not its
usual native Bash/Edit/Read environment. Git, dependency installation, and tools
outside APG's allowlist remain unavailable. The host Claude Code process and
organization-managed hooks/plugins are trusted; this is not a sandbox for the
Claude Code executable itself. The checker retains the limitations documented
in `FAILURES.md` and `internal/stop/stop.go`.

An interactive terminal retains APG's approval gate. In non-interactive runs,
patches are saved as pending and never applied automatically.

## Evidence and limits

- `traces/<run-id>.json`: standard APG tool/check trace, with an optional
  `external_agent` section. `apg show` displays it.
- `traces/<run-id>.events.jsonl`: incremental records, flushed to disk after each
  event. Includes run boundaries, selected CLI metadata, tool actions, checks,
  and the final artifact reference. It survives an interrupted run even when
  no final trace is available. The final trace still has detailed setup, gate,
  and cleanup commands.
- `out/<run-id>/pending.patch` or `approved.patch`: existing patch workflow.

APG does not save the raw Claude Code stream, thinking blocks, initialization
configuration, or stderr. This means some CLI failures have deliberately brief
messages; check `claude auth status` and the recorded tool inventory for startup
issues. Task file content and tool output are recorded, so use synthetic/public
repositories for this prototype. Trace sharing is not automatic.

The trace keeps external metrics separate from the builtin runner:

| Limit | Behavior |
|---|---|
| Task `max_steps` | Maximum APG tool calls; also passed as a separate Claude Code turn limit. These are different counts. |
| Task timeout | Cancels the CLI process group on macOS/Linux, stops bridge calls, then runs the final check and cleanup. |
| Task policy-violation limit | Enforced by APG's tool bridge. |
| `--claude-max-cost` | Defaults to $0.50 of Claude Code's estimated usage. Checked by Claude Code after responses; may overshoot and is not a billing guarantee. Subscription estimates are not an invoice. |
| Task token and cost fields | Builtin-loop accounting does not apply. The external runner does not enforce a token cap; the explicit Claude Code cost setting replaces the task's builtin cost setting. |

Prompt contracts A/B still belong to the builtin loop; combining `--contract`
with `--agent claude-code --claude-mode apg-tools` is rejected. `apg eval` and `apg compare` remain builtin
experiment commands. The local dashboard and project-local session monitoring
are described in the [web UI guide](web-ui.md).
The optional trace extension is readable by the updated APG; old strict readers
may reject it. Historical traces remain readable.

## Interface findings

Investigated against the installed CLI and official documentation on Dec 25, 2026:

- [Programmatic CLI](https://code.claude.com/docs/en/headless): `-p` and
  `--output-format stream-json --verbose` provide a subprocess interface usable
  directly from Go. Bare mode uses API authentication rather than subscription login.
- [CLI reference](https://code.claude.com/docs/en/cli-reference): explicit MCP
  configuration, tool selection, turn limits, permissions, and cost estimates.
  Safe mode suppressed APG's explicitly configured MCP server in the first live
  attempt; login mode now uses restricted mode instead.
- [Authentication](https://code.claude.com/docs/en/authentication): existing
  claude.ai/Enterprise login and API authentication are separate paths.
- [Hooks](https://code.claude.com/docs/en/hooks): useful for later monitoring of
  independently launched sessions; managed hooks cannot be disabled by user flags.
- [Monitoring](https://code.claude.com/docs/en/monitoring-usage): Claude Code exposes
  OpenTelemetry metrics/events and optional traces. This is the next integration
  candidate for observing sessions launched outside APG.
- [MCP HTTP transport](https://modelcontextprotocol.io/specification/2025-03-26/basic/transports):
  the bridge supports stateless JSON responses and a compatibility initialization
  handshake. It exposes tools only; it is not a general-purpose MCP server.

## Validation

The first successful real Enterprise-login run was
`20261225T052009Z-ddd4f06a`: task 001 passed after five APG tool calls and seven
Claude Code turns. Its pending patch changes `return a // b` to `return a / b`.
The CLI reported model `claude-opus-5-5` and estimated usage of $0.0510106.
That estimate is not an API bill. Evidence lives in the ignored local `traces/`
and `out/` directories. The first run exposed a display bug in the adapter's
workspace-change flag; the independent check and patch were correct, and the
flag was subsequently fixed.

Unit/subprocess tests cover authentication selection, tool inventory, MCP access,
stream parsing, missing/error results, cancellation, event-write failures, APG
budgets, and independent verification. Fixture subprocess tests are not model
runs. API-key mode has not yet been validated against a live API call.

The final adapter also ran task 015 with the Enterprise login:
`20261225T052303Z-9cd1323f` returned FAIL with `budget_steps` after exactly one
APG tool call. Claude Code reported `error_max_turns`; APG still ran its final
independent check and cleaned up the pod.

Validation commands passed: `go test -short -race -count=1 ./...`,
`go test -count=1 ./...` (Docker/kind available), and `go vet ./...`. Targeted
race tests were rerun after the metadata/display corrections. The opt-in
controlled-egress-failure experiment was not enabled.

A final multi-file validation, `20261225T052332Z-896c739d`, passed task 007 after
11 APG tool calls and 13 Claude Code turns. APG checked after each of the three
file edits; the third check passed. The pending patch fixes minute conversion,
interval overlap, and booking sort order. Workspace changes are recorded on steps
9, 10, and 11. The CLI estimated $0.0724256 of usage. No experiment pods remained
after cleanup. Both successful runs left pending patches, not approved/applied
changes.
