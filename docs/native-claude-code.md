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
result. It does not make the existing task checks complete or immune to malicious
code imported by pytest; the recorded limits in `FAILURES.md` still apply. Changes
to protected test files fail their existing hash checks. Added hidden tests and
more rigorous evaluator protocols remain future work.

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
own data needs. `apg eval` and `apg compare` remain builtin-runner commands.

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

For the v1.2 release, the full Go suite ran against Docker. The native lifecycle
fixtures passed for a repair, test tampering, and timeout; the observed
evaluation fixture also passed. A real dashboard-started Claude Code 2.1.347
run on task 001 passed with two recorded native tool calls, a saved patch, and a
versioned independent finding. Rechecking that frozen output added a second
PASS finding without changing the original trace; both survived a dashboard
restart.

Real Docker fixture tests exercised the complete native lifecycle without model
calls: a correct repair passed, test tampering failed, a timeout still ran final
evaluation, source files stayed unchanged, and run containers were removed.
Boundary tests exercised model-domain connectivity, denied unrelated/proxy-private
destinations, blocked direct egress, and a credential-free network-disabled evaluator.
These are fixtures, not claims of a successful native Claude Code model run.

After the one-time Docker sign-in, the university-login path was validated with
two real native Claude Code runs on Dec 26, 2026. Neither run used API-key auth.
APG does not silently use the existing API key.

Official interfaces: [development containers](https://code.claude.com/docs/en/devcontainer),
[authentication](https://code.claude.com/docs/en/authentication),
[CLI reference](https://code.claude.com/docs/en/cli-reference).

Final validation on Dec 25, 2026: `go test -count=1 ./...`,
`go test -short -race ./...`, `go build -o bin/apg ./cmd/apg`, and `go vet ./...`
passed with Docker running. The default native command stopped at its explicit
missing-login preflight (`20261225T230302Z-9148d5f0038eff96`); it made no model call
and did not fall back to API billing. Runtime resources were removed afterward.


### Live university-login verification — Dec 26, 2026

| Task | Run ID | Result | Observed native calls | Claude Code turns | Final evaluator checks |
|---|---|---|---|---|---|
| 001: arithmetic repair | `20261226T055252Z-6ecd4faf49fbec41` | PASS | 2 Bash calls | 3 | 1 |
| 007: three-file booking repair | `20261226T055312Z-e76d8457c81b8655` | PASS | 2 Bash calls | 3 | 1 |

Both used Claude Code 2.1.347, model `claude-opus-5-5`, native-container mode, and
`auth=login`. The advertised tool inventory included Bash, Read, Edit, Write,
and the other native tools; Claude Code chose Bash for these repairs. APG did
not replace them with its MCP tools. Each agent exited successfully before its
final snapshot was evaluated in a distinct, network-disabled container.

Task 001 changed floor division to normal division. Task 007 corrected minute
conversion, booking sort order, and interval overlap. Both patches were deferred
for review, not applied. CLI usage estimates were $0.2116036 and $0.1406322
respectively; subscription usage estimates are not API invoices.

Full traces and incremental journals are in the local ignored `traces/` directory,
with pending patches in `out/<run-id>/pending.patch`. No cleanup errors were
recorded, and no managed runtime containers, networks, or temporary workspace
volumes remained afterward. The dedicated login volume persists for later runs.
