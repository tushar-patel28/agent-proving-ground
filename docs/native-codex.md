# Codex CLI controlled experiments

Codex CLI is APG's second external agent. APG runs `codex exec --json` with Codex's own tools in a disposable container, saves the CLI's reported item events as they arrive, freezes the workspace, and checks the result in a separate container. The dashboard and `apg run` can start one task; `apg eval` and `apg compare` can compare Codex with Claude Code on the same versioned task set.

## Setup

From the repository root, build the evaluator, agent, and Codex-only proxy images:

```sh
go build -o bin/apg ./cmd/apg
docker build -t apg-sandbox:dev sandbox/
docker build -t apg-codex-native:dev sandbox/codex-native/
docker build -t apg-codex-egress:dev sandbox/egress-codex/
./bin/apg codex-login
```

`codex-login` opens Codex's device sign-in in a terminal and stores that login in the `apg-codex-login` Docker volume. The task repository is not mounted during sign-in. Alternatively, set `OPENAI_API_KEY` in the environment and use `--codex-auth api-key` in CLI runs. The local dashboard uses the dedicated login volume.

```sh
./bin/apg run 001 --agent codex
./bin/apg eval --set dev --agent codex
./bin/apg eval --set dev --agent claude-code
./bin/apg compare <codex-eval-id> <claude-eval-id>
```

Use the same task split and checker versions for a meaningful comparison. `apg compare` warns when agents, models, permissions, or other settings differ; it refuses different sets or split hashes unless explicitly forced. The dashboard offers **Codex CLI** in its agent selector and shows its reported items, patch, and independent finding.

## Evidence and limits

Codex's [JSONL event stream](https://github.com/openai/codex/blob/main/codex-rs/exec/src/exec_events.rs) identifies command execution, file-change, MCP tool, and other item events. APG records those item IDs and reported command/output text, plus final agent messages. It omits reasoning. A file-change item can list paths without a diff, and a file edited through a shell command may not produce a separate file-change item. APG's patch comes from comparing the frozen final workspace with the starting task, regardless of which item events Codex emitted. Codex reports token usage, but the JSONL stream does not give APG an authoritative model ID or cost estimate. APG leaves those fields unknown and does not infer tool calls from a diff.

Codex's task time limit is enforced by APG. Its CLI does not enforce APG's `max_steps`, token, or USD budget fields; those limits are shown as unsupported in the run evidence. Codex runs with its internal sandbox disabled **inside** APG's outer Docker boundary, so its native commands can work in the task workspace. The container has a read-only root, disposable writable workspace, limited memory and CPU, and no direct internet route. A separate proxy permits OpenAI HTTPS domains. The evaluator has no login or model network. A task can read the login inside its agent container; remove the credential later with `docker volume rm apg-codex-login` when no run is using it.

The installed container CLI is pinned in `sandbox/codex-native/Dockerfile`. APG does not claim the same telemetry depth for Codex and Claude Code. Recorded item counts are not a common measure of work across agents. A PASS means only that the versioned checker passed on the frozen files.

The integration was first exercised with a live subscription-login Codex CLI 0.174.0 run on task 001. The automated suite also covers a Codex container lifecycle, dashboard launch, and a Codex-versus-Claude comparison using fixed traces. A later [22-task cross-agent benchmark](benchmark-v2-results.md) ran Codex and Claude Code with native tools and published their patches, traces, and independent findings. Its task 015 result demonstrates why the unsupported Codex step limit matters.

We chose Codex over Aider for this adapter test because Codex documents [structured JSONL events for non-interactive runs](https://developers.openai.com/blog/eval-skills), while Aider's [documented scripting interface](https://aider.chat/docs/scripting.html) describes one-message CLI runs and terminal output rather than a comparable structured item stream.
