# Agent Proving Ground roadmap

APG's long-term goal is to let people study coding agents in two ways:

1. **Controlled experiments:** run an agent on a defined task in an isolated
   workspace, capture its actions and changes, then evaluate a frozen result
   independently.
2. **Observed work:** collect evidence from an agent working outside APG, without
   claiming that APG controlled or isolated that session.

Claude Code was the first external agent; Codex CLI is the second. “Native tools” means each CLI keeps
its own tool definitions and agent loop; it does not mean experiments must run
on the user's computer. The intended product is a hosted web app with remote
isolated workers, plus an optional local collector for observed sessions. A
self-hosted installation can use the same interfaces later.

This is a living product roadmap. Update the current state and next milestone
when capabilities ship or the product direction changes. The earlier course
plan remains available in Git history and is not a development process.

## APG v1 release boundary

APG v1.2 is the completed local, single-user product: controlled native-tool
Claude Code experiments, external Claude Code observation, durable evidence,
versioned independent checks, and a dashboard for inspecting results. The full
Go suite passed with Docker, including native and observed evaluator containers.
A real web-started Claude Code run passed task 001, produced a patch and tool
timeline, and passed a second evaluation of the saved output. The job and both
findings remained visible after restarting the dashboard.

Remote workers, accounts, hosted access, and broader agent support below are
post-v1 product directions. They are outside the v1 release and are not required
to call this local project complete.

## Where APG stands now

| Capability | Current state | Main gap |
| --- | --- | --- |
| Agent adapters | Built-in loop, constrained Claude Code, native Claude Code, and [native Codex CLI](native-codex.md) use the run-level contract for configuration, capabilities, cancellation, events, and artifacts. A live Codex task passed through the same journal and independent evaluation path. | Prove the contract on remote workers and an agent with only logs or final artifacts. |
| Controlled runs | Claude Code and Codex CLI run in isolated agent containers on a separate worker process. A remote setup command matches the dashboard's committed checkout, builds images, signs in on the worker, and starts a private tunnel. APG freezes each workspace and evaluates it in a separate container. | Workers still need Docker and their own login. Remote operation has not yet been exercised on a second physical machine. |
| Event evidence | Controlled runs and observed sessions write incremental records through a common durable JSONL event store, including event relationships. Workers upload controlled events and artifacts to the web server. Jobs retain links and checksums across restarts. | Data is held by one local web server; multiple users need ownership checks and managed storage. |
| Evaluation | New native runs retain a frozen snapshot, task and task-set fingerprints, exact checker bytes, and immutable findings. Rechecks add a finding without changing the original trace. Eligible observed sessions can receive a separately labeled check of frozen files. The task-set evaluator and comparison command accept both external agents. A [v1 Haiku/Sonnet comparison](experiments.md) and a [22-task v2 Claude Code/Codex comparison](benchmark-v2-results.md) are published with evidence. The active [v3 set](tasks.md) replaces four flawed cases and preserves the v2 split. | Older runs lack saved snapshots. Native agent limits still differ, v3 awaits model runs, and a checker cannot prove general correctness. |
| Monitoring | Project-local Claude Code hooks capture session events and workspace checkpoints from sessions launched outside APG. This path was exercised with a real host Claude Code session. | Collection and viewing are tied to the same computer; there is no secure upload to an account. |
| Web experience | The local dashboard queues native experiments, shows worker activity, changes, and evaluation, and supports cancellation. Job claims and results survive a server restart. | A separate worker must be started; there are no accounts, hosted access, or cross-run comparison in the UI. |

A controlled PASS means the configured check passed on the frozen output. It is
not a general measure of code quality. Observed changes show what changed during
a session window, not necessarily who made every edit. Keep those meanings clear
in reports and comparisons.

## Path to the product

Milestones are ordered by dependency. Finish a usable slice before opening the
next one; small fixes and documentation updates can accompany each slice.

### 1. Durable run and job records — complete for the local app

- Persist job state, run identity, task identity, and artifact references so a
  server restart does not erase or strand an experiment.
- Give controlled and observed evidence stable lookup paths through the same
  application API. Retain the incremental journal and make recovery from an
  interrupted run explicit.
- Keep the current local dashboard working against these records.

**Shipped:** a run started in the UI remains discoverable after restarting
APG, with links to available events and artifacts and a truthful final or
interrupted state. The local server holds one job-directory lock. This is the
first foundation for moving the web app and workers onto different machines.

### 2. Versioned, execution-independent evaluation — complete for retained outputs

- Give task sets and evaluators immutable version identifiers. Record them with
  each result alongside the input snapshot and available evidence.
- Make evaluators consume outputs and evidence without depending on how the
  agent was launched. Preserve the native runner's separate evaluator boundary.
- Support rerunning a newer evaluator against retained evidence as a new result,
  without rewriting historical verdicts. Define when an observed session has
  enough evidence for a meaningful optional evaluation.

**Shipped:** the same frozen output can be evaluated again and both findings
remain attributable to their exact task and evaluator versions. Observed work
is eligible only with complete frozen files, no omitted untracked content, and
a starting snapshot matching the chosen task baseline. Older runs have no
retained output for retrospective rechecks.

### 3. Remote controlled experiments

- Package the native-tool agent and evaluator for an isolated remote worker.
  Keep the agent workspace, credentials, network access, and evaluator separate.
- Move jobs from the web service to a worker through a queue or equivalent
  durable handoff. Stream events back as they happen and retain artifacts after
  worker shutdown.
- Exercise cancellation, timeouts, worker failure, cleanup, and resource limits
  on the remote path. Validate supported host architectures and container setup.

**Current slice:** the web server now persists versioned queued jobs and is no
longer the execution process. A separate worker claims jobs over an
authenticated API, runs the existing native adapter and isolated containers,
and uploads events, traces, frozen outputs, patches, and evaluation records.
Leases, cancellation requests, artifact hashes, and one terminal commit per job
are implemented. The server now requeues lost claims automatically, preserves
their received events, fences expired workers, and stops after three attempts.
Crash and replay cases are covered by local HTTP tests. The remote worker
setup now matches the dashboard's committed checkout, builds selected images,
signs in on the worker machine, and manages an SSH tunnel with a temporary
token. Next, run an end-to-end experiment with the worker on a second machine
and exercise worker crashes and network loss with real containers.

**Done when:** APG can start and inspect a Claude Code native-tool experiment
from a browser on another computer, without Docker on that viewer's machine.

### 4. Hosted accounts and private data

- Add user accounts and ownership checks to every run, event, task, artifact,
  and observed session before exposing the service publicly.
- Give each user a supported way to authenticate their own Claude Code usage.
  Do not share the project's university login or place agent credentials in the
  evaluator or trace. Define credential rotation and removal.
- Add retention controls, quotas, and clear cost reporting for hosted runs.
  Test isolation between users and protect uploaded repository content.

**Done when:** separate users can run and inspect their own experiments through
the hosted app without gaining access to each other's data or credentials.

### 5. Monitoring from anywhere

- Turn the local Claude Code hook collector into an opt-in client that can send
  events to an authenticated APG account. Buffer events while offline and
  resume without duplicates.
- Let the user choose which projects and evidence to send. Make redaction,
  retention, and deletion behavior visible before upload.
- Show remote observed sessions beside controlled runs while retaining their
  distinct evidence and evaluation labels.

**Done when:** someone can run Claude Code in their own project, then inspect
that session in the hosted APG dashboard without running the APG web server
locally.

### 6. Comparison and extensibility

- Add comparison views for runs on the same versioned task and evaluator,
  including outcomes, tool activity, time, cost, and changed artifacts. Flag
  differences in agent mode or evidence coverage instead of hiding them.
- Improve artifact navigation and exportable reports for review and research.
- Add another agent through the adapter contract once its execution and
  observation interfaces are understood. Report only the capabilities it
  actually exposes.

**Done when:** users can compare reproducible experiments and observed work
without treating unlike evidence as equivalent, and APG can add an agent
without rewriting the runner or evidence model.

## Working priorities

The next optional product direction is **remote controlled experiments**. Prove
that boundary before opening a public hosted service. APG v1 is complete at the
local release boundary above; no remote milestone is needed to finish v1.
The CLI remains available for automation while the web app grows. Update this
section when a milestone finishes, rather than leaving every area perpetually
marked “partial.”
