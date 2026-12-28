# APG goals

APG should support both controlled agent experiments and observation of agents
working elsewhere. Claude Code is the first external agent. This is a living
product roadmap, not the course `PLAN.md` or a requirement to write a packet for
every change. Update it when a meaningful capability lands or the direction
changes.

## 1. Separate the runner from the built-in agent — partial

The built-in Claude loop and constrained Claude Code now use one execution-phase
adapter contract. Each declares configuration and capabilities; the runner
supplies cancellation through the execution context and a durable event sink,
and adapters report saved artifacts. The built-in loop no longer owns setup,
final evaluation, or cleanup. Native-container Claude Code still has a separate
container/export lifecycle and has not been migrated to this adapter contract.
Capability reporting will matter more as agents with only logs or final
artifacts are added.

## 2. Persist events as they happen — partial

Controlled Claude Code runs and observed sessions now use the same durable
JSONL event envelope and append layer. Records have stream IDs, event IDs,
parent IDs, timestamps, source, type, and payload. Observed hook processes can
append concurrently; a partial trailing line after a crash is discarded on the
next append. Older observed event files remain readable. Native tool results
link to tool uses, and observed hook events link to the session start. The
built-in agent now writes run, tool, message, and check events through this
store as they happen. Native-container Claude Code still writes its journal
from its separate lifecycle; common lifecycle handling across all execution
modes remains.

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

## 5. Prove monitoring with an external process — partial

Project-local Claude Code hooks record sessions launched outside APG. The
collector, settings connection, timeline, and session-start/final workspace
snapshots have been exercised with a disposable project and a real host Claude
Code 2.1.347 session using the university login. That session made a Read and
Edit call, and APG captured both results and the frozen one-file diff. Captured
changes show what happened during a session window, not who made each edit.

## Next milestones

1. Bring the native-container runner into the adapter lifecycle without
   weakening its frozen export and separate evaluator boundary.
2. Generalize and version evaluators for controlled and observed work.
3. Add comparison and better artifact navigation in the local UI.
