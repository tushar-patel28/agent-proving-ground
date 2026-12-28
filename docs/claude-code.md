# Constrained Claude Code adapter

This optional mode runs the host Claude Code CLI with APG's `read_file`, `write_file`, and `run_command` tools over a local MCP bridge. Claude Code owns its agent loop, but APG restricts available tools and runs task commands in a network-restricted kind pod. It differs from the default [native container mode](native-claude-code.md), which retains Claude Code's own tools.

## Setup and run

Install Go, Docker Desktop, kind, kubectl, and the Claude Code CLI. From the repository root:

```sh
go build -o bin/apg ./cmd/apg
docker build -t apg-sandbox:dev sandbox/
kind create cluster --config sandbox/kind.yaml --name apg
kind load docker-image apg-sandbox:dev --name apg
./bin/apg run 001 --agent claude-code --claude-mode apg-tools --claude-auth login
```

If the `apg` kind cluster already exists, use it instead of creating another. The host CLI must already be signed in for `--claude-auth login`; run `claude auth login` if needed. An explicit `--claude-auth api-key` uses `ANTHROPIC_API_KEY` from the environment and may incur separate API charges. APG does not copy the host login into the task pod.

The bridge exposes only the tools allowed by the task contract, checks each call, and records the resulting steps. The host Claude Code process and its organization-managed configuration remain trusted; APG isolates the task pod, not the host executable. APG's independent checker decides PASS or FAIL. An interactive terminal retains the patch review gate; a non-interactive run saves a pending patch.

`traces/<run-id>.json` contains the final controlled trace, `traces/<run-id>.events.jsonl` contains incremental selected events, and `out/<run-id>/` contains the patch. The bridge records task content and tool output, so review evidence before sharing it. It does not save Claude Code's raw thinking or full stream. The checker can be incomplete or affected by code it executes; review the patch alongside the verdict.

The task's maximum steps limits APG tool calls and is also passed as a separate Claude Code turn limit; those counts differ. `--claude-max-cost` sets a Claude Code estimate cap, which can overshoot and is not a billing guarantee. Built-in runner token accounting does not apply to this mode. The local dashboard's primary controlled path uses native mode; `apg eval` and `apg compare` are built-in runner commands.

This adapter was exercised with a real university-login session during development. API-key mode has not been validated with a live model call. See [development](development.md) for the current test commands.
