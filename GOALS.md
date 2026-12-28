# APG goals

APG should support both controlled agent experiments and observation of agents
working elsewhere. Claude Code is the first external agent. This is a living
product roadmap, not the course `PLAN.md` or a requirement to write a packet for
every change. Update it when a meaningful capability lands or the direction
changes.

## 1. Separate the runner from the built-in agent — partial

Claude Code has a constrained APG-tools adapter and a native-container runner.
The original built-in Claude loop still has its own execution path. A shared
agent adapter with explicit configuration, execution, cancellation, event,
artifact, and capability contracts has not been extracted yet. Capability
reporting should allow detailed tool events for some agents and only logs or
final artifacts for others.

## 2. Persist events as they happen — partial

Controlled Claude Code runs write an incremental JSONL journal; observed
sessions persist hook events and workspace checkpoints as they arrive. They do
not yet use one storage interface or event schema. The shared schema needs
run/session IDs, event IDs, parent IDs, timestamps, source, payload type, and
safe recovery after interruption. Parallel tools and subagents must fit without
assuming a single linear sequence.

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
snapshots have been exercised with a disposable project and Claude-shaped hook
events. A real host Claude Code session has not yet validated this path; the
host currently resolves to API-key authentication rather than the university
login. Captured changes show what happened during a session window, not who
made each edit.

## Next milestones

1. Validate the monitoring hooks in a real Claude Code session using an
   explicitly chosen authentication path. Record what the installed CLI
   actually emits and correct any gaps.
2. Unify controlled and observed event storage with parent-child IDs and
   capability-aware adapters.
3. Extract the built-in loop behind the shared adapter contract.
4. Generalize and version evaluators, then add comparison in the UI.
