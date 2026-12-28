# Developing APG

APG is a Go project. Its main command and local web server are in `cmd/apg/`;
the controlled agent adapter contract is in `cmd/apg/adapter.go`, and Claude
Code integration and tool-event parsing are in `internal/claudecode/`. Task
execution and snapshot handling are in `internal/sandbox/`; traces and checks
are in `internal/trace/` and `internal/stop/`. Durable event records are in
`internal/eventstore/`. The synthetic tasks live in `tasks/`.

All controlled agents use the run-level adapter contract for configuration,
capabilities, cancellable execution, journaling, and artifacts. The built-in
loop and constrained Claude Code share APG's prepared sandbox and checker.
Native Claude Code uses its own freeze/export and separate-evaluator strategy
inside the same run-level contract; see the [roadmap](../GOALS.md).

From the repository root:

```sh
go build ./...
go test -short ./...
go vet ./...
```

The short suite skips checks that need running containers. With the relevant
Docker and kind setup available, run `go test ./...` for the full suite.
Fixture tests verify harness behavior without making model calls; label live
model runs separately when reporting results. See the
[native runner guide](native-claude-code.md) for image builds and login setup.

Keep each feature in a focused commit and push the working branch to the
personal GitHub repository. Update the relevant guide when a command, data
format, product behavior, or important limitation changes. Keep the README
useful as an entry point; put detailed setup or architecture in the guide that
owns it. There is no course-style packet, milestone form, or document approval
step for new work.

Preserve historical results and task evidence. If a check or task definition
changes, record it as a new version rather than silently making old outcomes
mean something different. The [course release section](../README.md#original-course-release-historical)
and numbered `docs/` packet are historical references.
