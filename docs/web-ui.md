# Local web UI

The web UI queues Claude Code or Codex CLI native-container experiments. A separate
worker process claims them using its dedicated container login. It shows live reported
activity, the exported patch, and the result from APG's separate evaluator.
It can also observe Claude Code sessions you start in connected local projects.

From the repository root:

```sh
go build -o bin/apg ./cmd/apg
./bin/apg web
# In a second terminal, from the same checkout:
./bin/apg worker --token-file traces/worker-token
```

Open [http://127.0.0.1:8765/](http://127.0.0.1:8765/). Use **Run experiment** to choose
an agent and task, then select **Start experiment**. The job appears in the
evidence library with a queue and worker status. Use the library filters and
search to find older runs and observed sessions. Opening a record shows its
progress, reported activity, changed files, and independent evaluation. You
can leave the page open while a worker finishes the run.
Controlled experiments require the [native Claude Code setup](native-claude-code.md#setup-and-claude-code-login) or [Codex CLI setup](native-codex.md#setup)
and Docker on the worker. The web server does not run agent or evaluator containers. Connecting a project for observation does not require
those containers or the APG container login.
Recent runs already stored under `traces/` appear in the evidence library. The
**Activity** tab shows the selected CLI's reported items and results; **Changes**
groups the saved patch by file; **Evaluation** shows the independent checker
outcome and any versioned rechecks. Observed sessions are labeled separately
and do not receive a controlled verdict.
Experiment jobs are saved under `traces/jobs/` when queued, claimed, and
finished. The worker heartbeats while running and sends events and artifacts
to the server. A web server restart keeps its jobs and claims. If a worker
stops, its 30-second lease expires. The server automatically queues another
attempt, even if no other worker is connected yet. A running attempt also has
a fixed deadline that heartbeats cannot extend. APG allows up to three
attempts; an exhausted job ends with an error. Only the current claim can
publish the final result, and replaying that result is safe. Earlier event
evidence remains under its original run ID and appears in the job's previous
attempts. A retry can repeat agent execution and incur model cost if the first
attempt ended before its result was committed. Cancel a
queued or running job from the dashboard. A running worker sees the request on
its next heartbeat and stops the agent, then uploads any final evidence.
APG permits one server at a time for a given traces directory.

## Worker on another machine

Install the same APG checkout and task set on the worker machine, build APG,
prepare the Docker images, and sign in to the selected CLI there. APG checks
the task and checker fingerprints before execution. The worker needs its own
`traces/` and `out/` directories; it uploads the event journal, trace, patch,
frozen output, and evaluation records to the web server. The evaluator
container receives no agent login credentials.

The server listens on loopback. Create a private SSH tunnel from the worker
machine to the machine running `apg web`, and copy the server's
`traces/worker-token` file privately to the worker. For example, on the worker:

```sh
ssh -N -L 8765:127.0.0.1:8765 user@dashboard-machine
# In another terminal on the worker, from the APG checkout:
./bin/apg worker --server http://127.0.0.1:8765 --token-file /private/path/worker-token
```

The token grants claim and upload access, so keep it private and do not put it
in Git. Plain HTTP worker connections are accepted only through a local
loopback address; a direct network address requires HTTPS. The web UI itself
remains local and single-user; this is a remote execution handoff, not a
public hosted service.

## Observe a project

Switch to **Observe project**, enter the absolute path to a local project, and choose
**Connect project**. APG adds four command hooks to that project's
`.claude/settings.local.json`: `SessionStart`, `PostToolUse`,
`PostToolUseFailure`, and `SessionEnd`. Existing settings and hooks are retained;
connecting the same project again does not duplicate the hooks. Start a new
Claude Code session in that project using your normal workflow. It appears in
**Observed sessions** with tool calls and results as they happen. The hooks write
to APG's ignored `observed/` folder even when the dashboard is closed. Keep the
APG executable at the same path after connecting, or connect again after moving
it. Project-local hooks may require the project's normal Claude Code trust flow.
Each session's `events.jsonl` is written as hooks arrive, with stable event IDs
and links back to the session start. Older per-event JSON records remain readable.
To stop observing that project, remove the APG `observe-hook` handlers from
`.claude/settings.local.json`. Previously recorded events remain in `observed/`
until you remove them.

An observed session is **not isolated** by APG. At
session start, APG captures a bounded baseline of Git-listed project files.
After each tool result it records which files differ from that baseline. At
session end it saves a second snapshot, so the Changes tab's tracked-file diff
does not drift when the project changes later. Pre-existing edits are excluded.
Untracked file names and hashes are compared, but their contents are not saved
or shown in the diff. `.claude/`, symlinks, and files beyond the capture limits
are skipped. The limits are 2,000 files, 16 MiB total, and 2 MiB per file;
incomplete captures are marked in the session. If the session-start hook did
not run, APG cannot reconstruct the baseline.

For an ended session with complete tracked-file copies, no untracked files, and
a start snapshot identical to a task's baseline repository, you can run
`./bin/apg evaluate-observed <session-id> <task-number>`. An optional `--check`
selects another checker. APG evaluates the frozen end files in a separate
container (requiring the APG evaluator Docker image) and shows the versioned
finding under **Evaluation**. Ineligible
sessions return a reason and receive no verdict. A check of observed files does
not establish who made the changes or that the session was controlled by APG.
APG's own project-local `.claude` settings are excluded from the task snapshot.

The changes occurred within the observed session window; APG cannot establish
which actor made them when people or other processes work concurrently. The
session has no PASS/FAIL verdict. Hook tool input and response text are stored
locally, truncated at 8 KiB per field. Tracked-file snapshots can contain
project content. Common Anthropic and GitHub token formats are redacted from
tool text, but this is not a general secret scanner. Do not share `observed/`
without review.

The server binds only to `127.0.0.1` and accepts experiment requests only from
its own page. Stop it with Ctrl-C. The login
remains in the selected agent's dedicated Docker volume on the worker, and the page never requests or
displays credentials. The cost field applies only to Claude Code and is its estimated USD cap, which
can overshoot and is not a billing guarantee. APG saves a pending patch for
review; starting a run does not apply it to this repository.

Use `./bin/apg web --port 9000` for another local port. `--tasks`, `--traces`,
`--out`, and `--observed` select the task, trace, patch, and observed-session
directories if you keep them outside the repository defaults. Run the command from the repository root so
Docker image paths and default directories resolve correctly.
