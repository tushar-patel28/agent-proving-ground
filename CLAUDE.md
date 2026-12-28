# Agent Proving Ground — development instructions

APG is now in post-course development. Tushar makes product decisions; the agent
handles implementation, testing, and useful documentation. The current direction
is controlled experiments and monitoring of external agents, starting with Claude
Code. See `docs/native-claude-code.md` for the native runner and separate evaluator.
See `docs/product-overview.md` for the distinction between controlled and
observed sessions.

`PLAN.md`, the course packet, and the historical evaluation logs describe the
course release. They are historical context, not a mandatory task-ID workflow.
New development does not require course approvals, milestone syncs, predictions,
or user-authored documents. Preserve historical evidence when changing behavior;
version new task sets/checks rather than relabeling old results.

- Inspect before changing code. Preserve user work.
- Build with `go build ./...`, vet with `go vet ./...`.
- Run relevant tests, then `go test ./...`. `go test -short ./...` skips container
  checks; report that distinction. Do not present fixture runs as model runs.
- Keep host credentials out of code and traces. Use explicit authentication paths.
  The native agent uses a dedicated container login; never extract host Keychain
  credentials or pass agent credentials into the separate evaluator.
- Route task execution through `internal/sandbox`; retain independent verification.
- State what ran, what changed, and material limitations. Update the README or
  owning guide when behavior, setup, data formats, or important limits change.
  Keep docs useful and proportional; do not create course-style paperwork.
- Keep `GOALS.md` aligned with shipped capabilities and the next milestone.
- Make a separate commit for each coherent feature and push the working branch
  to Tushar's personal GitHub repository periodically, as requested. New
  branches use `codex/`.
