# Developing APG

APG is a Go application with a local CLI and dashboard. Tushar decides product direction; contributors implement, test, and document the resulting behavior. Keep changes in focused commits and push the working branch to the personal GitHub repository periodically.

## Code map

| Area | Location |
| --- | --- |
| CLI, dashboard, jobs, agent adapters, evaluation records | `cmd/apg/` |
| Native Claude Code execution and isolation | `internal/claudecode/`, `sandbox/claude-native/`, `sandbox/egress/` |
| Native Codex CLI event parser and images | `internal/codexcli/`, `sandbox/codex-native/`, `sandbox/egress-codex/` |
| Original kind-based runner and builtin loop | `internal/sandbox/`, `internal/loop/`, `internal/policy/`, `internal/stop/` |
| Durable event journal | `internal/eventstore/` |
| Controlled trace schema | `internal/trace/` |
| Task fixtures and checks | `tasks/` |

The built-in loop, constrained Claude Code, native Claude Code, and native Codex CLI use one run-level adapter contract for configuration, capabilities, cancellation, events, and artifacts. Native runs freeze the agent workspace and check it in a separate container. Observed sessions use project hooks; they are not controlled runs. See [product behavior](product-overview.md), [Claude Code](native-claude-code.md), [Codex CLI](native-codex.md), and [data formats](trace-schema.md).

## Build and test

From the repository root:

```sh
go build ./...
go test -short ./...
go vet ./...
```

The short suite skips container-dependent tests. With Docker and the relevant local setup available, run `go test ./...` for the full suite. Fixture tests exercise behavior without model calls; report live CLI runs separately. The native guides cover image builds and login.

Inspect before changing code and preserve user work. Keep credentials out of code and traces, use explicit authentication paths, and never pass agent credentials into the evaluator. Keep controlled execution isolated and evaluation independent. When a task or checker changes, record a new version so older results keep their original meaning. Update the owning guide for changes to setup, behavior, data formats, or material limits. The [roadmap](roadmap.md) tracks shipped capabilities and the next product milestone.
