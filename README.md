# Agent Proving Ground

Agent Proving Ground (APG) is a local workbench for studying coding agents. Controlled experiments support Claude Code and Codex CLI; local observation currently supports Claude Code.

| Mode | What APG records | What the result means |
| --- | --- | --- |
| Controlled experiment | CLI-reported activity, a frozen workspace, a patch, and an independent check in a separate container. | PASS or FAIL for the selected task's checker. |
| Observed session | Hooks from Claude Code in a connected local project, a tool timeline, and a frozen tracked-file diff. | Evidence of activity during the session; observation alone has no verdict. |

APG also includes a built-in agent loop and a constrained Claude Code adapter for earlier experiments. The native container mode is the main controlled workflow.

## Start a controlled experiment

Install Go 1.27.3 or newer and start Docker Desktop. From the repository root:

```sh
go build -o bin/apg ./cmd/apg
docker build -t apg-sandbox:dev sandbox/
docker build -t apg-claude-native:dev sandbox/claude-native/
docker build -t apg-egress:dev sandbox/egress/
./bin/apg claude-login
./bin/apg web
```

In a second terminal, from the same checkout, start the execution worker:

```sh
./bin/apg worker --token-file traces/worker-token
```

`claude-login` signs in to Claude Code inside APG's dedicated container using your own account. The web server queues experiments; the separate worker claims them and runs the agent and evaluator containers. Open [http://127.0.0.1:8765/](http://127.0.0.1:8765/), choose a task, and select **Start experiment**. Inspect **Activity**, **Changes**, and **Evaluation** when it finishes. APG saves a patch for review; it does not apply it to your project. To run the worker on another machine, use the [remote worker setup](docs/remote-worker.md).

To select Codex CLI instead, build its [agent and proxy images](docs/native-codex.md), run `./bin/apg codex-login` in a terminal, and choose **Codex CLI** in the dashboard. Codex reports item events and token usage; its CLI does not report a cost estimate or enforce APG's turn and cost limits.

To run from the terminal or check the saved output again:

```sh
./bin/apg run 001 --agent claude-code
./bin/apg run 001 --agent codex
./bin/apg show <run-id>
./bin/apg recheck <run-id> --check path/to/check.sh
```

Rechecking adds a versioned finding and keeps the original result. See [native Claude Code setup and isolation](docs/native-claude-code.md) for authentication options and limits.

To evaluate the current v3 task set across agents, run `apg eval --set dev --agent codex` and `apg eval --set dev --agent claude-code`, then `apg compare <eval-id-a> <eval-id-b>`. Use `--set held-out --held-out-ok` for the held-out set. See [task definitions and versioning](docs/tasks.md) for the v3 changes. The [22-task Claude Code and Codex report](docs/benchmark-v2-results.md) preserves the earlier v2 results and explains why four cases were replaced.

## Observe your own Claude Code session

Start the dashboard with `./bin/apg web`. Under **Observe a project**, connect the absolute path to a local project, then start Claude Code in that project as usual. APG's project hooks record events and file checkpoints. Observation does not require the container login or Docker. An eligible completed capture can later receive a separately labeled check of its frozen files. See [dashboard and monitoring](docs/web-ui.md) for capture rules and data handling.

## What APG covers now

APG stores incremental event journals, run and job records, frozen outputs, and versioned evaluation findings on the web server. The worker sends evidence back as it runs. Completed jobs and findings remain available after restarting the dashboard. A controlled PASS means the selected checker passed on the frozen output; it does not certify general code quality. Observed activity does not prove who made each change.

The full Go suite passed with Docker for this worker change. A real queued Claude Code task 001 was claimed by a separate local worker process, passed its independent check, and uploaded 34 events, a patch, frozen files, and the evaluation record to the web server. The worker has not yet been tested on a second physical machine. This is a single-user product developed on macOS with Apple silicon; full native operation on other platforms has not been validated.

The [v1 held-out evaluation](docs/experiments.md) compares native Haiku and Sonnet on seven tasks. The [v2 cross-agent evaluation](docs/benchmark-v2-results.md) ran all 22 tasks with native Claude Code and Codex CLI. Its patch review found a checker PASS that violated a requirement, a native-agent limit mismatch, and a hidden check that caught a missed requirement. V3 replaces the four flawed cases; it has not yet been run across agents.

For contributors, run `go build ./...`, `go test -short ./...`, and `go vet ./...`. The full `go test ./...` includes container checks when Docker and the relevant local setup are available. See [development](docs/development.md) for the test and architecture map.

## Documentation

- [Product behavior and evidence boundaries](docs/product-overview.md)
- [Native Claude Code experiments](docs/native-claude-code.md)
- [Native Codex CLI experiments](docs/native-codex.md)
- [Dashboard and monitoring](docs/web-ui.md)
- [Remote worker setup](docs/remote-worker.md)
- [Task definitions](docs/tasks.md)
- [Data formats](docs/trace-schema.md)
- [Experiment results and method](docs/experiments.md)
- [Benchmark v2 cross-agent report](docs/benchmark-v2-results.md)
- [Development](docs/development.md)
- [Roadmap](docs/roadmap.md)
- [Optional constrained Claude Code adapter](docs/claude-code.md)

The earlier course release and its reports remain in Git history. The current guides describe the local product as it evolves.
