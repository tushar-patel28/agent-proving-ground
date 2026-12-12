# Agent Proving Ground

`apg` is a Go command-line harness for testing a coding agent under control:
- It runs a Claude model (`claude-haiku-5-5`) as a coding agent on small, synthetic Python tasks.
- Each run happens inside a locked-down pod on a local kind (Kubernetes in Docker) cluster.
- Every step the agent takes is recorded as a JSON trace.
- A hidden check, which the harness runs itself, decides PASS or FAIL. The agent's word is never the verdict.
- A human gate decides whether the agent's changes leave the pod.

This is a course final project (INFO7375, Fall 2026). Every result below is from one machine, the author's Mac, and is labelled the way [docs/07-evidence.md](docs/07-evidence.md) labels it.

## Where each part lives

| Part | Where |
|---|---|
| **Agent loop** | [`internal/loop/loop.go`](internal/loop/loop.go) (`Run`), wired up in [`cmd/apg/main.go`](cmd/apg/main.go) |
| **Tools and permission policy** | `read_file`, `write_file` and `run_command` in [`internal/loop/loop.go`](internal/loop/loop.go). Every call goes through `Policy.Check` in [`internal/policy/policy.go`](internal/policy/policy.go) first. |
| **State** | the conversation, the pod's `/workspace` (reached only through [`internal/sandbox`](internal/sandbox/sandbox.go)), the trace ([`internal/trace`](internal/trace/trace.go)), and the eval log |
| **Stop condition** | [`internal/stop/stop.go`](internal/stop/stop.go): after any step that changes `/workspace`, the hidden check runs, and a pass stops the run |
| **Human gate** | [`internal/gate/gate.go`](internal/gate/gate.go): it shows the diff and the check result, asks approve / refuse / defer, and binds the answer to the diff's SHA-256 |

The full table, with the budget and the verdict, is in [docs/08-artifact.md, "Where each required part lives"](docs/08-artifact.md#where-each-required-part-lives).

## What you need

**Tested only on macOS 27.2.1, arm64 (Apple silicon), with Docker Desktop.** Not on Linux, Intel Macs or Windows. On systems other than macOS and Linux, the gate cannot detect a terminal and always defers.

| Tool | Tested version | Install |
|---|---|---|
| Go | go1.27.3 darwin/arm64 | [go.dev/dl](https://go.dev/dl/) |
| Docker Desktop | engine 29.7.2 | [docs.docker.com/desktop](https://docs.docker.com/desktop/) |
| kind | v0.33.0 (node image `kindest/node:v1.37.0`) | [kind quick start](https://kind.sigs.k8s.io/docs/user/quick-start/#installation) |
| kubectl | v1.37.2 | [kubernetes.io/docs/tasks/tools](https://kubernetes.io/docs/tasks/tools/) |
| An Anthropic API key | optional; only for runs with the agent | [console.anthropic.com](https://console.anthropic.com/) |

- **Go dependency:** the Anthropic Go SDK is the only one ([go.mod](go.mod)).
- **Sandbox image:** Python 3.12.16 and pytest 9.2.0, built from a pinned base ([sandbox/Dockerfile](sandbox/Dockerfile)). You do not need Python on the host.
- **Full versions:** [docs/08-artifact.md, "Toolchain"](docs/08-artifact.md#toolchain) lists them, with the command that printed each one.

## Quick start

Start Docker Desktop, then, from the repo root:

```
./demo.sh
```

**What it does:**
1. It checks that `go`, `docker`, `kind` and `kubectl` are installed and that Docker is running.
2. It builds `bin/apg`.
3. It builds the sandbox image `apg-sandbox:dev` if it is missing.
4. It creates a kind cluster named **`apg`** from [`sandbox/kind.yaml`](sandbox/kind.yaml) if it is missing.
5. It loads the image into the cluster.
6. It runs task 001 once, and prints the result line, the trace path, and the command that prints the trace.

**What it leaves alone:**
- It never deletes or recreates a cluster.
- It does not use a cluster called `kind` you may already have (D39).
- Creating the cluster does switch your current kubectl context to `kind-apg`.

**API key:**
- **With `ANTHROPIC_API_KEY` set in your environment,** it runs the agent. That makes a few calls to the Anthropic API, about $0.001 in all. Then the gate asks you approve / refuse / defer.
- **Without the key,** it runs only the hidden check (`--no-agent`). That costs nothing, and the expected result is `001  FAIL  steps=0  reason=check_failed`, because the task's bug is still there.
- Never put the key in a file in this repo.

**What a run on the author's Mac printed** (Dec 12, 2026, with the key set and stdin not a terminal, so the gate deferred):

```
001  PASS  steps=4  reason=check_passed  gate=deferred  trace=traces/20261212T181211Z-2a9fe0cb.json
```

The full output, the run without the key, and the prerequisite failures are in [`evidence/demo/`](evidence/demo/) and [docs/08, "Quick path"](docs/08-artifact.md#quick-path-demosh).

## Manual commands

[docs/08-artifact.md](docs/08-artifact.md#commands-in-order) gives each step with its expected output. In short:

```
go build -o bin/apg ./cmd/apg
docker build -t apg-sandbox:dev sandbox/
kind create cluster --config sandbox/kind.yaml        # creates cluster "apg", context kind-apg
kind load docker-image apg-sandbox:dev --name apg

./bin/apg run 001                  # one task with the agent (API call); --no-agent runs only the check
./bin/apg eval --set dev           # the 9 dev tasks (API calls, about $0.015); appends to results/eval-log.jsonl
./bin/apg show <run_id>            # print a trace step by step; looks in traces/, then evidence/traces/
./bin/apg compare contract=A,commit=6d7bafe,set=held-out \
                  contract=B,commit=6d7bafe,set=held-out \
                  --traces evidence/traces   # compare evals from the log; read-only, no key needed
go test ./...                      # the tests; the kind-backed ones skip if cluster "apg" is not up
```

## Results

Every number here is from [docs/07-evidence.md](docs/07-evidence.md), on synthetic tasks, with one model (`claude-haiku-5-5`). **Label: model output**: real runs, with the verdict decided by each task's hidden check. Read them with [the honest limits](docs/07-evidence.md#honest-limits-t52), which say what a sample this size can and cannot show.

**Dev evaluations** (9 dev tasks: 7 expected to PASS, 2 failure cases that should FAIL; one run per task):

| Eval | Code | Expected-PASS passed | Failure cases returned FAIL | UNEXPECTED | Est. cost |
|---|---|---|---|---|---|
| `20261114T010304Z-8011b8a0`: first dev eval | `0345130` | 7/7 | 2/2 | 0 | $0.01613 |
| `20261117T230910Z-4e9d72ef`: after D26 (truncation fix) | `f74abc8` | 7/7 | 2/2 | 0 | $0.01762 |
| `20261117T234541Z-d3faff4f`: after D28/D29 (pids and disk limits) | `9eed69c` | 7/7 | 2/2 | 0 | $0.01473 |
| `20261118T030515Z-43a418b4`: contract B smoke run | `052b62b` | 7/7 | 2/2 | 0 | $0.01780 |
| `20261212T041434Z-28a969b2`: after the review fixes, on the pinned image | `3f26592` | 7/7 | 2/2 | 0 | $0.01682 |

**Held-out evaluation (T5.1).** It compared two prompt contracts on 7 held-out tasks (4 normal, 3 failure cases), 5 rounds each, 70 runs in all, at `6d7bafe`. A and B differ only in the system prompt.

| Contract | Normal-task runs passed | Failure-task runs returned FAIL | Denied tool calls | Est. cost |
|---|---|---|---|---|
| A | 20/20 | 15/15 | 0 | $0.04711 |
| B | 20/20 | 15/15 | 4 (all on 008) | $0.06637 |

- **Outcomes:** all 70 runs had the expected outcome, with 0 harness errors.
- **What a PASS means here.** A PASS means passing the frozen checks, not meeting the full spec. A human review of the 40 held-out PASS diffs found:
  - leftover files
  - fixes that miss documented behaviour the tests do not cover
  - see [docs/07](docs/07-evidence.md#review-of-the-40-held-out-pass-diffs-t52) and [FAILURES.md](FAILURES.md) F1–F3
- **What it cannot show:**
  - **Pass rate:** both contracts were at the ceiling, so pass rate cannot tell A and B apart.
  - **Other differences:** in steps, tokens, cost and denials, they come from one sample of 35 runs per contract, with no significance test.
  - **Coverage:** the tasks are few and were written by the author, so this is no estimate of performance on new tasks.
  - See [Honest limits](docs/07-evidence.md#honest-limits-t52).

## What ran, and what did not

**What ran** (details and labels in docs/07):
- **The evaluations above.**
- **Isolation tests,** which tried to break each pod limit from inside a real pod: non-root, no capabilities, no privilege escalation, no writes outside `/workspace` and `/tmp`, no service-account token, no egress, CPU, memory, processes and disk. Every limit held ([docs/07, "Isolation tests"](docs/07-evidence.md#isolation-tests-t41)).
- **A controlled failure:** egress briefly open after the pod is Ready, triggered on purpose, caught, and recovered ([docs/07](docs/07-evidence.md#controlled-failure-t61-premortem-p2)).
- **A review by a fresh Claude Code session** with no prior context of the project, read-only, at `fec8f39` ([docs/09](docs/09-audit-note.md)). It reported 13 findings. Tushar judged all 13 genuine, and each was fixed in code or addressed in the docs (D33–D38).
- **The full test suite and `demo.sh`** on the new cluster "apg", Dec 12, 2026 ([docs/08](docs/08-artifact.md)).

**What did not run, or is not checked:**
- **Untested stops and gate decisions** ([docs/04, "Not checked"](docs/04-plan.md#not-checked)):
  - The `refusal` stop has no test.
  - Eviction for disk use ending a run was not tested end to end.
  - `budget_tokens`, `budget_cost`, `policy_violation_limit`, `error`, `max_tokens`, and gate `void` and `error` were seen only in tests with fakes, never in a real run.
- **Open items from the Gap Account** ([docs/09, "What is still open"](docs/09-audit-note.md#what-is-still-open)):
  - No reviewer has checked the changes made after the review (D33–D38).
  - The held-out set has not been rerun on the rebuilt image.
  - The held-out 015 and 016 traces are unreviewed.
  - The kind node image is not pinned.
  - The root filesystem is not read-only.
  - Pending patches are read but never run.
  - Prices were never checked against billing.
- **Fresh clone and stranger run:** these steps have not yet been followed from a fresh clone (T7.2) or by someone who did not build the project (T7.3).

## Changes since the pitch

Each change links to its row in the [PLAN.md decision log](PLAN.md#decision-log).

- **Go** ([D1](PLAN.md#decision-log)): the whole platform is in Go. The pitch film was resubmitted with the Go stack on Oct 22, 2026.
- **kind from the start** ([D16](PLAN.md#decision-log), [D27](PLAN.md#decision-log)): the pitch brief planned plain Docker first. Task 001 ran on kind on Nov 12, so kind is the only sandbox. No Docker sandbox was written; Docker only builds the image.
- **Claude Code wrote the agent loop** ([D14](PLAN.md#decision-log)): the pitch said it would be hand-written. The Anthropic Go SDK is unchanged.
- **Added tools** ([D15](PLAN.md#decision-log)): `apg compare`, `apg show`, the denied column, [FAILURES.md](FAILURES.md), and `demo.sh`.
- **The controlled failure is P2, not P1** ([D32](PLAN.md#decision-log)): the egress gap after the pod is Ready replaced P1, "the agent edits or deletes the test file". Test edits are allowed, and the checks still catch them by hash. The checks are unchanged.
- **Changes after the review by a fresh Claude Code session** ([D33–D38](PLAN.md#decision-log); [docs/09](docs/09-audit-note.md)), all made after the held-out runs:
  - D33: the gate and `apg show` never print control characters raw
  - D34: pending patches are described as copies leaving the pod
  - D35: the controlled-failure test is env-gated and catches with independent probes
  - D36: strict contract decoding
  - D37: a pinned sandbox image
  - D38: documentation fixes
- **A dedicated cluster "apg"** ([D39](PLAN.md#decision-log)): `apg` used to talk to kind's default cluster `kind`, which on another machine could be an unrelated cluster without the sandbox config. It now uses only `kind-apg`, and `demo.sh` creates that cluster from [`sandbox/kind.yaml`](sandbox/kind.yaml).

## Packet index

| Doc | What it covers |
|---|---|
| [docs/01-brief.md](docs/01-brief.md) | The brief, written before the build |
| [docs/02-data-boundary.md](docs/02-data-boundary.md) | Every data source, where it lives, and how long it is kept |
| [docs/03-action-surface-map.md](docs/03-action-surface-map.md) | What the agent can do, the permission policy, and what it cannot stop |
| [docs/04-plan.md](docs/04-plan.md) | The steps of one run, and every way a run stops or refuses |
| [docs/05-gates.md](docs/05-gates.md) | The human gate and the build-time gates |
| [docs/06-premortem.md](docs/06-premortem.md) | Failures predicted before the build |
| [docs/07-evidence.md](docs/07-evidence.md) | What ran, with labels, and its limits |
| [docs/08-artifact.md](docs/08-artifact.md) | How to run it, command by command |
| [docs/09-audit-note.md](docs/09-audit-note.md) | Predictions, the reviewer's findings, judgments, failed cases, and the Gap Account |
| docs/10-transfer-reflection.md | Not written yet (T8.1) |
| [FAILURES.md](FAILURES.md) | Failures found in review and during the build |
| [SOURCES.md](SOURCES.md) | Tools, models and sources used |
| [FRICTIONAL.md](FRICTIONAL.md) | The author's own log of friction during the build |

Other references: [docs/trace-schema.md](docs/trace-schema.md) (every trace field), [tasks/README.md](tasks/README.md) (the 16 tasks), and [PLAN.md](PLAN.md) (the build plan and decision log).

## License

MIT ([LICENSE](LICENSE)).
