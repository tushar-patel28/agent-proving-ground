# 08 — Artifact

Drafted by Claude Code, reviewed by Tushar
Date: Dec 9, 2026; updated Dec 11 and Dec 12, 2026 (T7.1: demo.sh, D39)

This doc says what the working system is and how to run it, command by command. Each result carries one of four labels:
- **model output:** a real run with `claude-haiku-5-5`, on the date given
- **fixture output:** ran without the model (build, tests, read-only commands)
- **code inspection:** read from the source, not run
- **not run:** not tried yet

## What the artifact is

- **Repo:** [github.com/tushar-patel28/agent-proving-ground](https://github.com/tushar-patel28/agent-proving-ground), public, MIT ([`LICENSE`](../LICENSE)).
- **Go module:** `github.com/tushar-patel28/agent-proving-ground` ([`go.mod`](../go.mod)).
- **What it is:** `apg`, a Go command-line harness. It runs a Claude model on small Python tasks inside a locked-down kind pod and records every step as a JSON trace. The task's hidden check decides PASS or FAIL. A human gate controls whether any change leaves the pod.
- **Commit it describes:** written for the code at `f40f3a1` (M5), and updated on Dec 11, 2026. The code has changed since `f40f3a1`:
  - `9e721df` (T6.1): `Kind.Start` got the test-only `skipEgressWait`, and `internal/sandbox/controlled_failure_test.go` was added.
  - T6.2, Dec 11, 2026:
    - D33: the gate and `apg show` never print control characters raw
    - D34: the gate's reason text for deferred runs
    - D35: the controlled-failure test is env-gated
    - D36: strict contract decoding
    - D37: the pinned sandbox image
  - T7.1, Dec 12, 2026:
    - D39: `apg` uses its own kind cluster, "apg" (context `kind-apg`), instead of kind's default "kind" (`kind-kind`)
    - `demo.sh`, the quick path below
  - No task check, contract or reference patch changed after `f40f3a1`.

## Toolchain

**Label: fixture output**, Dec 9, 2026, on Tushar's Mac. Each version comes from the command shown, run that day.

| Tool | Version | Command | Role |
|---|---|---|---|
| macOS | 27.2.1 (build 26B131), arm64 | `sw_vers`, `uname -m` | Host OS; the only platform tested |
| Go | go1.27.3 darwin/arm64 | `go version` | Builds and tests `apg` |
| Docker (Docker Desktop) | client 29.7.2, server 29.7.2 (linux/arm64) | `docker version` | Builds `apg-sandbox:dev`; runs the kind node |
| kind | v0.33.0 (go1.27.0 darwin/arm64) | `kind version` | Local Kubernetes cluster |
| Kubernetes node | v1.37.0, `kind-control-plane`, Debian 13 (cluster "kind", used until Dec 12). Since D39: v1.37.0, `apg-control-plane`, Debian 13, image `kindest/node:v1.37.0` (cluster "apg", created Dec 12, 2026) | `kubectl --context kind-kind get nodes -o wide`; since D39 `kubectl --context kind-apg get nodes -o wide` | The node the pods run on |
| kubectl | client v1.37.2 | `kubectl version --client` | `apg` drives every pod through it (`os/exec`) |
| git | 2.52.0 | `git --version` | Clone; the eval log records the commit |
| Anthropic Go SDK | `github.com/anthropics/anthropic-sdk-go/v2` v2.4.0 | from [`go.mod`](../go.mod) | Model calls; the only dependency |
| Sandbox image `apg-sandbox:dev` | Python 3.12.16, pytest 9.2.0, uid 1000. Rebuilt Dec 11, 2026 from a pinned base (D37): ID `sha256:5d65b2950779…` | `docker run --rm apg-sandbox:dev sh -c 'python --version; python -m pytest --version; id'` | Runs the task and its check in the pod |

Not needed to run `apg`: Claude Code (2.1.341 on Dec 9, 2026), the build agent that wrote the code, and a host Python. The tasks run in the image's Python, not the host's.

The model is fixed in code as `claude-haiku-5-5` ([`cmd/apg/main.go`](../cmd/apg/main.go), `const model`).

## Quick path: `./demo.sh`

```
./demo.sh            # from the repo root
./demo.sh --rebuild  # the same, but rebuild apg-sandbox:dev even if it exists
```

[`demo.sh`](../demo.sh) runs steps 0–4 and 6 below, in order, and stops at the first failure with a message.

**What it checks first** (and stops on):
- `go`, `docker`, `kind` and `kubectl` are on PATH. Every missing tool is listed in one message, with its install link and the tested version.
- The Docker daemon answers (`docker info`). If not, it says to start Docker Desktop.
- It then prints the four versions and the platform, with a note if the platform is not macOS arm64, the only one tested. It does not stop on that.
- It prints whether `ANTHROPIC_API_KEY` is set, never its value.

**What it does, and its side effects:**
1. **Builds `bin/apg`** (step 1).
2. **Builds `apg-sandbox:dev` only if it is missing** (step 2), or always with `--rebuild`. It prints the image ID.
3. **Creates the kind cluster "apg" from `sandbox/kind.yaml` only if it is missing** (step 3).
   - It never deletes or recreates a cluster, and it does not touch a cluster called "kind" (D39).
   - `kind create cluster` also sets the current kubectl context to `kind-apg` in your kubeconfig.
4. **Checks the cluster's kubelet `podPidsLimit`** (from the node's configz). If it is not 256, the cluster was not made from `sandbox/kind.yaml`, so demo.sh stops and prints the command to recreate it yourself.
5. **Loads the image into the cluster** (`kind load docker-image apg-sandbox:dev --name apg`, step 4).
6. **Runs task 001** (step 6):
   - **With `ANTHROPIC_API_KEY` set:** it first says the run calls the Anthropic API (about $0.001). It then runs `./bin/apg run 001`. On a terminal, the gate asks approve / refuse / defer. Without a terminal on stdin, it says the gate will defer, copying the diff to `out/<run_id>/pending.patch`.
   - **Without the key:** it says so, and runs `./bin/apg run 001 --no-agent`. That runs only the hidden check, with no model call. On the untouched repo the expected result is `FAIL reason=check_failed`.
7. **Prints:** the result line, the trace path, and the `./bin/apg show <run_id>` command for the run.
   - **Exit codes:** demo.sh exits 0 when `apg` gave a verdict, PASS or FAIL. It exits 1 when a check or step failed, and 2 when `apg` had a harness error or an option was unknown.
- **Files it leaves:** `bin/apg`, `traces/<run_id>.json`, and `out/<run_id>/` (all git-ignored).
- **What it never touches:** `results/eval-log.jsonl`, or anything else that is committed.

**Evidence** (all Dec 12, 2026, on Tushar's Mac, at `1aa1380` plus the uncommitted T7.1 changes):
- **With the key** (*model output*, stdin `/dev/null`, [`evidence/demo/20261212-demo-with-key.txt`](../evidence/demo/20261212-demo-with-key.txt)):
  - Cluster "apg" did not exist, so demo.sh created it from `sandbox/kind.yaml`. The node read `podPidsLimit: 256`.
  - The D37 image was found and not rebuilt, then loaded.
  - It printed `001  PASS  steps=4  reason=check_passed  gate=deferred  trace=traces/20261212T181211Z-2a9fe0cb.json`, est. $0.00075, 44 s in all.
  - The gate deferred because stdin was not a terminal, so nobody answered it.
  - The API key does not appear in the saved output (a `grep -cF` count of 0).
  - Trace: [`evidence/traces/20261212T181211Z-2a9fe0cb.json`](../evidence/traces/20261212T181211Z-2a9fe0cb.json). Every kubectl call in it has `--context kind-apg`.
- **Without the key** (*fixture output*, [`evidence/demo/20261212-demo-no-key.txt`](../evidence/demo/20261212-demo-no-key.txt)):
  - The cluster was reused, not recreated, and the image was not rebuilt.
  - It printed `001  FAIL  steps=0  reason=check_failed  gate=skipped  trace=traces/20261212T181233Z-14cd0ff9.json`, and demo.sh exited 0.
  - Trace: [`evidence/traces/20261212T181233Z-14cd0ff9.json`](../evidence/traces/20261212T181233Z-14cd0ff9.json).
  - `kind load` printed "not yet present on node" on this second run too, and loaded the image again.
- **Prerequisite failures** (*fixture output*):
  - [`evidence/demo/20261212-prereq-docker-down.txt`](../evidence/demo/20261212-prereq-docker-down.txt): Docker Desktop was really stopped. demo.sh exited 1 with the "start Docker Desktop" message.
  - [`evidence/demo/20261212-prereq-missing-tools.txt`](../evidence/demo/20261212-prereq-missing-tools.txt): each of go, docker, kind and kubectl was left off PATH in turn, and then all four were. Each run exited 1 and listed exactly the missing tools. An unknown option exited 2, and `--help` exited 0.
- **Code inspection only, not run:**
  - the `podPidsLimit` refusal (the new cluster read 256)
  - a failed `docker build`, `kind create cluster` or `kind load`
  - `apg` exiting 2
  - `--rebuild`
  - the interactive gate through demo.sh

## Commands, in order

Run from the repo root. Steps 1–4 make no model calls. Steps 6–7 call the Anthropic API and cost money (about $0.001 for one run of 001, and about $0.015 for a dev eval, from the runs below).

### 0. Prerequisites

Start Docker Desktop. Check that each tool in the table above prints a version.

### 1. Build apg

```
go build -o bin/apg ./cmd/apg
```

- **Expected:** no output, exit 0, and a `bin/apg` binary (`/bin/` is git-ignored).
- **Evidence (fixture output, Dec 9, 2026, at `ae5f017`):** it exited 0. In the same session, `go build ./...` exited 0, `go vet ./...` exited 0 with no output, and `go test -short ./...` printed `ok` for all 10 packages (`cmd/apg`, `contracts`, `internal/budget`, `internal/gate`, `internal/loop`, `internal/policy`, `internal/sandbox`, `internal/stop`, `internal/trace`, `scripts/split`). `-short` skips the tests that need Docker or kind. For the full suite, see "Full test suite" below.

### 2. Build the sandbox image

```
docker build -t apg-sandbox:dev sandbox/
```

- **Expected:** an image `apg-sandbox:dev`, built from `python:3.12-slim` pinned by digest, with pytest 9.2.0 and its dependencies pinned, and user `apg` (uid 1000) ([`sandbox/Dockerfile`](../sandbox/Dockerfile)).
- **Since D37 (Dec 11, 2026)** the Dockerfile pins:
  - **The base image:** `python:3.12-slim@sha256:5b5fe805d367…` (Python 3.12.16, Debian 13.8, as published on Nov 24, 2026).
  - **pytest and its dependencies:** `pytest==9.2.0`, `iniconfig==2.3.1`, `packaging==26.3`, `pluggy==1.7.0`, `Pygments==2.21.0`, the versions `pip freeze` showed in the old image.
- **Why not the base the runs used.** Every run up to Dec 11 used the image built on Nov 11 (ID `sha256:563da4cf9a41…`), from the Nov 5 build of `python:3.12-slim` (Debian 13.7). That base was no longer on this Mac, and the tag's digest on Docker Hub had moved to the Nov 24 build, whose layers differ, so it could not be pinned. The old image is kept locally as `apg-sandbox:pre-d37`.
- **Old and new compared** (*fixture output*, Dec 11, 2026):
  - the same Python 3.12.16, the same `pip freeze --all` (including pip 25.0.1), uid 1000, `PYTHONDONTWRITEBYTECODE=1`, workdir `/workspace` and GNU sed 4.9
  - Debian 13.7 then, 13.8 now
  - The full suite passed on the new image (below). A dev eval on it has not been run yet.
- **Evidence:** built in T1.1, Nov 11, 2026 ([`PLAN.md`](../PLAN.md), T1.1). **Fixture output, Dec 9, 2026:** `docker image inspect apg-sandbox:dev` shows created `2026-11-12T03:54:15Z` (Nov 11, 22:54 ET) and ID `sha256:563da4cf9a41…`. Inside the image it printed Python 3.12.16, pytest 9.2.0, and `uid=1000(apg)`. The image was not rebuilt on Dec 9.

### 3. Create the kind cluster

```
kind create cluster --config sandbox/kind.yaml   # the file names the cluster "apg"
```

- **Expected:** a cluster named `apg`, with kubectl context `kind-apg`. The config sets kubelet `podPidsLimit: 256` ([`sandbox/kind.yaml`](../sandbox/kind.yaml), D28).
- **Why "apg" (D39, Dec 12, 2026).** The name is fixed in [`internal/sandbox/kind.go`](../internal/sandbox/kind.go) (`ClusterName`, `KubeContext`), and `apg` passes `--context kind-apg` on every kubectl call.
  - Until Dec 12 the context was `kind-kind`, the context of kind's default cluster name. So on another machine, `apg` would have used any existing cluster called "kind", even one made without this config.
  - `TestClusterNameInSync` keeps the name the same in Go, `sandbox/kind.yaml` and `demo.sh`.
  - Every run recorded before Dec 12 used the cluster "kind". The evidence below for Nov 17 and Dec 9 is about that cluster.
- **Evidence, cluster "apg":** created by `demo.sh` from this config on Dec 12, 2026. Its node read `podPidsLimit: 256`, and the full suite, the isolation tests included, passed on it ([`evidence/build/20261212-full-suite-apg.txt`](../evidence/build/20261212-full-suite-apg.txt)).
- **Evidence, the old cluster "kind":** the cluster was recreated from this config on Nov 17, 2026 (D28 in [`PLAN.md`](../PLAN.md)), and the isolation tests ran on it ([`evidence/isolation/20261117-isolation-d29.txt`](../evidence/isolation/20261117-isolation-d29.txt)). **Fixture output, Dec 9, 2026:** `kind get clusters` printed `kind`, and the node `kind-control-plane` was `Ready`, age 22d.
- You do not create the namespace `apg-sandbox` by hand. `Start` applies it with each pod (code inspection, `internal/sandbox/kind.go`).

### 4. Load the image into kind

```
kind load docker-image apg-sandbox:dev --name apg
```

- **Expected:** the image is in the node's image store. The pod spec sets `imagePullPolicy: Never`, so a pod never pulls from a registry (code inspection, `internal/sandbox/kind.go`).
- **Evidence:** loaded into cluster "apg" by `demo.sh` on Dec 12, 2026 ([`evidence/demo/20261212-demo-with-key.txt`](../evidence/demo/20261212-demo-with-key.txt)). The older evidence that follows is about the cluster "kind" (without `--name`): loaded in T1.1 ([`PLAN.md`](../PLAN.md), T1.1). The D37 image was loaded on Dec 11, 2026. The node then listed `docker.io/library/apg-sandbox:dev` at `sha256:5d65b2950779…` (*fixture output*). **Fixture output, Dec 9, 2026:** `docker exec kind-control-plane ctr -n k8s.io images ls` lists `docker.io/library/apg-sandbox:dev` with the same digest as on the host, `sha256:563da4cf9a41…`. `crictl images` shows a different ID, `0ab850781246…`, because it prints the image config's digest rather than the index digest.
- Repeat this step after every rebuild in step 2.

### 5. Set the API key (environment only)

```
export ANTHROPIC_API_KEY=...   # your own key; set it in your shell, never in a file in this repo
```

- The SDK reads `ANTHROPIC_API_KEY` from the environment (`anthropic.NewClient` in [`internal/loop/loop.go`](../internal/loop/loop.go), `NewAnthropicClient`). The repo holds no key, and no trace or log records it ([`docs/02-data-boundary.md`](02-data-boundary.md)).
- Steps 1–4 and 8–9 need no key.

### 6. Run task 001

```
./bin/apg run 001
```

- **Expected:** one result line, `001  <PASS|FAIL>  steps=N  reason=<exit reason>  gate=<decision>  trace=traces/<run_id>.json`, and the trace file. Exit code 0 on PASS, 1 on FAIL, 2 on a usage or harness error (code inspection, `cmd/apg/main.go`).
- **The gate:** in a terminal, the gate shows the diff and asks approve / refuse / defer. Approve writes `out/<run_id>/approved.patch`. If stdin is not a terminal (for example `< /dev/null`), it defers: the diff is copied to `out/<run_id>/pending.patch` for later review and is not applied (D34).
- **Evidence (model output, Nov 13, 2026; answered by Tushar in a real terminal):** `001  PASS  steps=4  reason=check_passed  gate=approved` ([`docs/03-action-surface-map.md`](03-action-surface-map.md), "The export path: the human gate"). Trace: [`evidence/traces/20261113T224740Z-a9a2c258.json`](../evidence/traces/20261113T224740Z-a9a2c258.json). Patch: [`evidence/patches/20261113T224740Z-a9a2c258.approved.patch`](../evidence/patches/20261113T224740Z-a9a2c258.approved.patch).
  - docs/03 quotes that line without its `trace=` field. The field has been in the result line since T1.3 (code inspection, `cmd/apg/main.go`).
  - That trace is schema v0, so `apg show` prints only its header. The run in step 8 is a later v1 trace of the same task.

### 7. Run the dev eval

```
./bin/apg eval --set dev
```

- **Expected:** a table with one row per dev task (001–005, 009, 010, 013, 014). The columns are task, expected, verdict, outcome, steps, denied, exit reason and cost, followed by a summary. The gate always defers.
- **Side effect:** it appends one line to [`results/eval-log.jsonl`](../results/eval-log.jsonl) and regenerates [`results/EVAL-LOG.md`](../results/EVAL-LOG.md). Both are committed files, so a run leaves the tree changed.
- **Evidence (model output, Nov 17, 2026, at `9eed69c`):** eval `20261117T234541Z-d3faff4f`. 7/7 expected-PASS tasks passed, 2/2 failure cases (013, 014) returned FAIL, 0 UNEXPECTED rows, est. $0.01473 in 3m51s ([`docs/07-evidence.md`](07-evidence.md), "Dev eval after D29 (Nov 17, 2026)").
- The held-out set needs `--held-out-ok` (`./bin/apg eval --set held-out --held-out-ok`). It is reserved for the T5.1 runs already done (docs/07, "Held-out results (T5.1)").

### 8. Show a trace

```
./bin/apg show <run_id>                   # looks in traces/, then evidence/traces/ (cmd/apg/show.go)
./bin/apg show evidence/traces/<run_id>.json
```

- **Expected:** a header (run, task, model, prompt version, verdict, exit reason, gate, budget used/limit), then each step: what the model asked for, the policy verdict, the commands tagged `[agent]` or `[harness]`, the output sent back, and whether `/workspace` changed. Then the final check and the gate. Add `--full` for the uncut output.
- **Evidence:** Tushar reviewed the first dev eval's 013 and 014 traces with `apg show` ([`docs/07-evidence.md`](07-evidence.md), "First dev eval (T3.3)", his review notes).
- **Fixture output, Dec 9, 2026:** `NO_COLOR=1 ./bin/apg show evidence/traces/20261117T234541Z-dfbdcbda.json` exited 0 and printed 142 lines. The header and the gate section:

```
run 20261117T234541Z-dfbdcbda
trace    evidence/traces/20261117T234541Z-dfbdcbda.json
task     001-fix-function   pod apg-dfbdcbda
started  2026-11-17T23:45:41Z   took 15.1s
model    claude-haiku-5-5   prompt 77d9d716f423
verdict  PASS   exit reason check_passed   loop stop check_passed
gate     deferred (batch)
budget   steps 4/10  tokens 5,727/100,000  cost $0.00074/$0.02
         time 8.4s/300s  denied 0/3
...
gate
  decision  deferred (batch)
  reason    eval mode: the gate always defers; nothing is exported unattended
  diff      sha256 cbdbe61d2d21… (193 bytes)
  shown     nothing
  exported  out/20261117T234541Z-dfbdcbda/pending.patch
```

That trace is from Nov 17, 2026, so it has the reason text from before D34. A run today reads "eval mode: the gate always defers: the diff is copied to out/ for later review, not applied". The `exported` line shows the copy that was written.

### 9. Compare two sets of evals

```
./bin/apg compare contract=A,commit=6d7bafe,set=held-out \
                  contract=B,commit=6d7bafe,set=held-out \
                  --traces evidence/traces
```

- **Expected:** per-task rows and totals (normal, failure, all) with deltas, plus any warnings about differences between the sides. It is read-only: no model calls, no sandbox, no API key, and no files written.
- **Evidence (fixture output, Nov 18, 2026):** this exact command, exit 0, full output in [`evidence/compare/20261118-t51-a-vs-b.txt`](../evidence/compare/20261118-t51-a-vs-b.txt). A golden test checks it against docs/07's T5.1 tables (`TestCompareT51MatchesDocs07`, [`cmd/apg/compare_test.go`](../cmd/apg/compare_test.go)).
- `--traces evidence/traces` is needed in a clone, because `traces/` is git-ignored and the T5.1 traces are committed under `evidence/traces/`.

### Full test suite

```
go test ./...
```

- **Expected:** `ok` for every package. `TestControlledFailureP2` skips unless `APG_CONTROLLED_FAILURE=1` is set (D35), because it opens egress on purpose and needs the internet; run it on its own with the command in docs/07. The suite includes the tests that start real kind pods (`internal/sandbox`, for example the isolation tests) and run each task's check in `apg-sandbox:dev` (`cmd/apg/tasks_test.go`). No test calls the model; the loop tests use fake clients.
- **Fixture output, Dec 12, 2026, at `1aa1380` plus the uncommitted T7.1 changes, on the new cluster "apg" (D39):**
  - `go build` and `go vet` exited 0, and `go test -count=1 ./...` printed `ok` for all 10 packages (`cmd/apg` 34.5 s, `internal/sandbox` 78.3 s)
  - `TestIsolationPids` logged `kubelet configz podPidsLimit: 256` on `apg-control-plane`, and `TestKindLifecycle` ran `kubectl --context kind-apg ...`
  - afterwards `kubectl --context kind-apg -n apg-sandbox get pods` printed `No resources found`
  - Full output: [`evidence/build/20261212-full-suite-apg.txt`](../evidence/build/20261212-full-suite-apg.txt).
- **Fixture output, Dec 11, 2026, at `33020f7` plus the uncommitted D37 Dockerfile, on the D37 image, with Docker and the cluster up:**
  - exit 0, and `ok` for all 10 packages (`cmd/apg` 33.2 s, `internal/sandbox` 84.3 s)
  - `TestControlledFailureP2` was the only test skipped
  - afterwards no pod was left in `apg-sandbox`
  - Full output: [`evidence/build/20261211-full-suite.txt`](../evidence/build/20261211-full-suite.txt).
- **Fixture output, Dec 9, 2026, at `ae5f017`, with Docker and the cluster up:** exit 0, `ok` for all 10 packages (`cmd/apg` 34.4 s, `internal/sandbox` 81.4 s, the rest under 1 s). Afterwards, `kubectl --context kind-kind -n apg-sandbox get pods` printed `No resources found`, so no pod was left behind.

## Where each required part lives

**Label: code inspection**, at `f40f3a1`.

| Part | Where |
|---|---|
| **Loop** | [`internal/loop/loop.go`](../internal/loop/loop.go), `Run`: sends the task, runs each tool call in the sandbox, and sends the results back. `messages` holds the whole conversation. [`cmd/apg/main.go`](../cmd/apg/main.go), `runTaskWith` and `runAgent`, wires the pod, loop, check and gate together. |
| **Budget** | [`internal/budget/budget.go`](../internal/budget/budget.go): `Limits.Before` (steps, denied calls) and `Limits.Fits` (worst-case tokens and cost before each model call, D21), plus `EstimateCost`, the only price table. `loop.Run` calls both before every model call. The timeout is `context.WithTimeout` in `runAgent` (`cmd/apg/main.go`). The contract's limits are filled with harness defaults in `cmd/apg/main.go`. |
| **Tools** | The `read_file`, `write_file` and `run_command` definitions, and `runTool`, in [`internal/loop/loop.go`](../internal/loop/loop.go). The surface is mapped in [`docs/03-action-surface-map.md`](03-action-surface-map.md). |
| **Permission policy** | [`internal/policy/policy.go`](../internal/policy/policy.go), `Policy.Check`, called for every tool call in `loop.Run` before anything runs. [`internal/policy/sed.go`](../internal/policy/sed.go) holds the sed script parser. |
| **State** | The conversation (`messages` in `loop.Run`). The task repo in the pod's `/workspace`, reached only through the [`internal/sandbox`](../internal/sandbox/sandbox.go) interface ([`kind.go`](../internal/sandbox/kind.go) runs kubectl via `os/exec`). The trace record, [`internal/trace/trace.go`](../internal/trace/trace.go) (`Trace`, `Write`, strict `Decode`; fields in [`docs/trace-schema.md`](trace-schema.md)). The eval log, `results/eval-log.jsonl` (written by `cmd/apg/eval.go`). |
| **Stop condition** | [`internal/stop/stop.go`](../internal/stop/stop.go), `Checker.AfterStep`: it fingerprints `/workspace` after each step, and if it changed, kills stray processes and runs the hidden check; a pass stops the run. `loop.Run` calls it after every step (D22). |
| **Human gate** | [`internal/gate/gate.go`](../internal/gate/gate.go), `Run`: shows the diff and check result, asks approve / refuse / defer, binds the answer to the diff's SHA-256, and rebuilds the diff before export (D12, D23). [`cmd/apg/term.go`](../cmd/apg/term.go), `isTerminal`, decides whether stdin is a terminal. `cmd/apg/main.go` calls `gate.Run`. |
| **Verdict** | Each task's hidden `check.sh` (for example [`tasks/001-fix-function/check.sh`](../tasks/001-fix-function/check.sh)), run by the harness in the pod. The model's word is never the verdict (D11). |

## What does not run, or was not tested

**Label: not run**, as of Dec 9, 2026; updated Dec 12, 2026 (T7.1).

- **Fresh clone:** these steps have not been run from a fresh clone. Every run so far was in Tushar's working copy, with a cluster and image already in place. T7.2 will clone into a new folder, follow only the README, and record the result here.
- **demo.sh:** it ran on Dec 12, 2026, only on Tushar's Mac and only with a non-terminal stdin, so its interactive gate was not exercised. The paths listed under "Code inspection only" in the quick path were not run.
- **One machine:** tested only on Tushar's Mac (macOS 27.2.1, arm64, Docker Desktop). Not on Linux, Intel, Windows, or a second Mac. On systems other than macOS and Linux, `isTerminal` is always false, so the gate always defers (code inspection, `cmd/apg/term_other.go`; [`docs/03-action-surface-map.md`](03-action-surface-map.md)).
- **No model run on Dec 9:** the most recent model runs are the T5.1 held-out evals of Nov 17, 2026 ([`docs/07-evidence.md`](07-evidence.md)). This doc made no model calls.
- **Image and cluster not rebuilt on Dec 9:** steps 2–4 were checked against the existing image (Nov 11) and cluster (Nov 17), not run again.
- **README:** rewritten for T7.1 on Dec 12, 2026. No one has yet followed it from a fresh clone (T7.2) or as a stranger (T7.3).
