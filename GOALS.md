# APG goals

APG should support both controlled agent experiments and observation of agents
working elsewhere. Claude Code is the first external agent. This is a living
product roadmap, not the course `PLAN.md` or a requirement to write a packet for
every change. Update it when a meaningful capability lands or the direction
changes.

## 1. Separate the runner from the built-in agent — complete for current agents

The built-in Claude loop, constrained Claude Code, and native-container Claude
Code now enter through one run-level adapter contract: configuration,
capabilities, journal location, cancellable execution, and artifact reporting.
The built-in and constrained agents additionally share the prepared-sandbox
execution-phase contract. Native Claude Code keeps its distinct freeze/export
and separate-evaluator strategy inside its adapter. Capabilities describe which
events and artifacts each mode can provide, so later agents can expose less
detail without pretending to have tool telemetry.

## 2. Persist events as they happen — complete for current modes

Controlled Claude Code runs and observed sessions now use the same durable
JSONL event envelope and append layer. Records have stream IDs, event IDs,
parent IDs, timestamps, source, type, and payload. Observed hook processes can
append concurrently; a partial trailing line after a crash is discarded on the
next append. Older observed event files remain readable. Native tool results
link to tool uses, and observed hook events link to the session start. The
built-in agent now writes run, tool, message, and check events through this
store as they happen. Both controlled execution strategies use the same journal
setup and record configuration and capabilities at run start. Native runs
retain start and finish records even when image preflight fails. A crash can
still lose an event that never reached APG; the journal preserves records
already written.

## 3. Make evaluation independent of execution — partial

The native runner exports a frozen workspace and checks it in a separate
container. The evaluator is still coupled to APG's synthetic task format.
Evaluators should accept versioned task definitions, output snapshots, and
available evidence, then produce versioned findings. That would allow optional
evaluation of externally observed work without changing historical results.

## 4. Build a focused local UI — partial

The dashboard has a run list, observed-session list, activity timeline, diff
viewer, and evaluation result for controlled runs. A comparison view and richer
artifact navigation remain. The CLI remains useful for automation and direct
experiments.

## 5. Prove monitoring with an external process — complete for Claude Code

Project-local Claude Code hooks record sessions launched outside APG. The
collector, settings connection, timeline, and session-start/final workspace
snapshots have been exercised with a disposable project and a real host Claude
Code 2.1.347 session using the university login. That session made a Read and
Edit call, and APG captured both results and the frozen one-file diff. Captured
changes show what happened during a session window, not who made each edit.

## Next milestones

1. Generalize and version evaluators for controlled and observed work.
2. Add comparison and better artifact navigation in the local UI.
3. Add another agent integration when its evidence and isolation needs are
   clear.
