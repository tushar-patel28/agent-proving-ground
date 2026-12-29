# Native Claude Code in APG

`apg run <task> --agent claude-code` now defaults to native-container execution.
Claude Code uses its own tool definitions, system prompt, agent loop, and project
configuration. APG does not substitute MCP file/command tools or inspect the
workspace after individual edits. The previous adapter remains available as
`--claude-mode apg-tools`; results from the two modes are different experiments.
The native runner enters through APG's common run-level adapter contract. It
declares its capabilities and journals configuration before image preflight,
while retaining the frozen export and separate evaluator described below.

## Setup and Claude Code login

Docker Desktop must be running. Build the images and APG:

```sh
docker build -t apg-sandbox:dev sandbox/
docker build -t apg-claude-native:dev sandbox/claude-native/
docker build -t apg-egress:dev sandbox/egress/
go build -o bin/apg ./cmd/apg
./bin/apg claude-login
```

The login command opens an interactive Claude Code sign-in inside a container.
Use your own Claude account in the browser. If the browser cannot reach
the container's localhost callback, use the URL and code-entry instructions
printed by Claude Code. Enter any authentication code in that terminal, not in
chat or a repository file.

The supported container login is separate from the host macOS Keychain login.
APG does not extract Keychain credentials. Authentication is stored in the named
Docker volume `apg-claude-login`. No task repository is mounted during sign-in.
Each agent container mounts this source read-only and copies only the credential
and account files into its temporary home. Task runs cannot modify the persistent
login volume. A refreshed temporary login is discarded with the run; if the stored
login expires, run `apg claude-login` again. Organization restrictions still apply.

```sh
./bin/apg run 001 --agent claude-code
./bin/apg run 007 --agent claude-code --claude-model sonnet
./bin/apg show <run-id>
```

API-key use is explicit, never a fallback:

```sh
# ANTHROPIC_API_KEY must already be exported in your shell.
./bin/apg run 001 --agent claude-code --claude-auth api-key
```

Docker receives the variable by name at exec time; its value is not embedded in
CLI arguments, the image, or APG configuration. The agent process and its code
can access credentials supplied inside its container. This prototype is for
trusted/public task repositories, not hostile multi-tenant workloads. Neither
login credentials nor API environment variables are supplied to the evaluator.

## Execution and verification

1. Resolve and record content-addressed agent, proxy, and evaluator image IDs.
2. Start an internal Docker network and a model-domain HTTPS proxy.
3. Start a non-root Claude Code container with a read-only root filesystem, no
   capabilities, no host directory or Docker socket mounts, 2 CPUs, 2 GiB memory,
   and a 256-process limit. Workspace, home, and temporary files have bounded
   memory-backed storage. Copy the task repository into a fresh workspace and
   initialize local git history so native git commands work.
4. Run `claude -p --output-format stream-json --verbose`. Native tools and project
   configuration are retained. No APG command allowlist or mid-run checker runs.
5. When Claude Code exits or times out, pause the container to freeze all writers.
   A fresh trusted exporter mounts its workspace read-only and streams an archive.
   APG accepts only regular files/directories and rejects path traversal, links,
   and special files; git metadata and Python caches are excluded. The snapshot
   is capped at 128 MiB / 20,000 entries. The agent is then removed.
6. Start a **different evaluator container** with its own workspace and no network,
   login volume, agent home, processes, or modified system packages. Copy the
   snapshot into it and run the task's original APG checker supplied by the harness.
   Keep the frozen snapshot and an exact copy of the checker for later evaluation.
7. Review the diff captured before evaluation. Non-interactive runs save a pending
   patch. APG never applies it automatically. Remove run containers, workspace
   volumes, proxy, and internal network; retain only evidence and the login volume.

The separate evaluator prevents agent environment changes from determining the
result. Task checks can still be incomplete or affected by code they execute
through pytest. Changes to protected test files fail their existing hash checks.
Review the patch as well as the verdict.

## Explicit experiment settings

- **Permissions:** defaults to `bypassPermissions` inside the isolated container
  so native actions do not wait for a person. This is an unattended experiment
  profile, not your interactive session's permission settings. Override with
  `--claude-permissions acceptEdits`, `default`, or `auto`; unattended permission
  requests are denied. APG records the chosen mode.
- **Network:** HTTPS to `.anthropic.com`, `.claude.ai`, and `.claude.com` through
  the proxy. Direct egress, private proxy destinations, and unrelated domains are
  denied. Package registries and GitHub are not enabled in this first profile.
  Python, pytest, git, curl, and ripgrep are installed; project dependencies beyond
  these need an appropriate image. Host plugins/MCP servers are not copied.
- **Turns:** task `max_steps` becomes Claude Code's turn limit, not a tool-call
  limit. Native tool calls may run concurrently. Background work is not killed
  between edits; the container is frozen and removed when the run ends.
- **Cost:** `--claude-max-cost` defaults to $0.50 of Claude Code's estimate. This
  can overshoot and is not an invoice or hard spending guarantee. APG does not
  enforce the builtin runner's task token cap or its task cost field here.
- **Timeout:** the task timeout bounds the agent phase. Setup, final verification,
  and cleanup have separate deadlines. A timed-out run is still evaluated.
- **Version:** the Dockerfile pins Claude Code 2.1.347, matching the installed host
  CLI used during development. Auto-update is disabled. Actual image IDs and the
  reported CLI/model versions are recorded for each run.

## Evidence

- `traces/<run-id>.json`: final verdict, evaluator/container IDs, image IDs,
  configuration, observed native tools, evaluator commands, and patch-review result.
- `traces/<run-id>.events.jsonl`: incremental selected CLI metadata, native tool
  calls/results with correlation IDs, evaluation completion, and cleanup outcome.
- `out/<run-id>/pending.patch` or `approved.patch`: existing review workflow.
- `out/<run-id>/snapshot/`: frozen output for future checks (up to 128 MiB).
- `out/<run-id>/evaluation-manifest.json`: task, task-set, and output fingerprints.
- `out/<run-id>/evaluations/`: separate immutable findings and exact checker bytes.

Thinking blocks and raw initialization payloads are omitted. Known API-key values
and common Anthropic token formats are redacted from recorded native tool text;
this is not a general secret-detection guarantee. Task content may appear in
traces, patches, and retained snapshots. Native telemetry is agent-reported,
not a complete OS audit. Review and delete retained outputs according to your
own data needs. `apg eval` runs a task set through this native adapter and
`apg compare` reads the resulting traces alongside earlier built-in evaluations.
The two runners' recorded steps, token coverage, and cost estimates have
different meanings; comparison output labels missing data and warns about
mode differences. See [experiments](experiments.md).

## Recheck a saved output

`./bin/apg recheck <run-id>` uses the saved snapshot and the current task
checker. Use `--check path/to/new-check.sh` to try a different checker. APG
starts a fresh, network-disabled evaluator container and saves a new finding;
the original trace and finding remain unchanged. The task contract and baseline
repository must still match the recorded task version. The checker and evaluator
image receive their own version fingerprints, so changed checks are visible in
comparisons. The dashboard lists all findings under **Evaluation**.

Runs made before snapshot retention do not have the frozen output needed for a
recheck. A patch alone may omit files and cannot stand in for that snapshot.

## Validation status

For APG v1.2, the full Go suite passed with Docker. Container fixtures covered successful repair, test tampering, timeout, cleanup, network boundaries, and the separate evaluator without making model calls. The university-login path was also exercised with real native Claude Code runs. A dashboard-started task 001 experiment passed with two recorded native tool calls and a saved patch; rechecking its frozen output added a second PASS finding, and both findings remained available after a dashboard restart.

The implementation pins Claude Code 2.1.347 in its container image. Actual image IDs and reported CLI/model versions are recorded per run. These checks were performed on macOS with Apple silicon; full native operation elsewhere has not been validated. API-key mode has not been validated with a live native model call.

The [benchmark v2 report](benchmark-v2-results.md) covers 22 native Claude Code runs beside Codex CLI. Its first Claude attempt also showed that an expired container login can fail after one successful task; the complete evaluations followed a fresh university sign-in.

Official interface references: [development containers](https://code.claude.com/docs/en/devcontainer), [authentication](https://code.claude.com/docs/en/authentication), and [CLI reference](https://code.claude.com/docs/en/cli-reference).
