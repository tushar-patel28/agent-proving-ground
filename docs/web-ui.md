# Local web UI

The web UI runs on your computer and starts Claude Code or Codex CLI native-container
experiments using the selected agent's dedicated container login. It shows live reported
activity, the exported patch, and the result from APG's separate evaluator.
It can also observe Claude Code sessions you start in connected local projects.

From the repository root:

```sh
go build -o bin/apg ./cmd/apg
./bin/apg web
```

Open [http://127.0.0.1:8765/](http://127.0.0.1:8765/). Choose an agent and task and
select **Start experiment**. You can leave the page open while the run finishes.
Controlled experiments require the [native Claude Code setup](native-claude-code.md#setup-and-claude-code-login) or [Codex CLI setup](native-codex.md#setup)
and Docker Desktop. Connecting a project for observation does not require
those containers or the APG container login.
Recent native runs already stored under `traces/` appear in the sidebar. The
**Activity** tab shows the selected CLI's reported items and results; **Changes**
shows the pending patch; **Evaluation** shows the independent checker outcome.
Experiment jobs are saved under `traces/jobs/` as they start, receive a run ID,
and finish. Restarting APG keeps completed jobs and their links to traces,
events, and patches. If APG stopped before a final trace was saved, the job
appears as **interrupted** and any event journal already written remains
viewable. An interrupted job has no final verdict. APG permits one server at a
time for a given traces directory, so a second server cannot mistake a live
job for an interrupted one.

## Observe a project

In **Observe a project**, enter the absolute path to a local project and choose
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
its own page. It runs one experiment at a time. Stop it with Ctrl-C. The login
remains in the selected agent's dedicated Docker volume, and the page never requests or
displays credentials. The cost field applies only to Claude Code and is its estimated USD cap, which
can overshoot and is not a billing guarantee. APG saves a pending patch for
review; starting a run does not apply it to this repository.

Use `./bin/apg web --port 9000` for another local port. `--tasks`, `--traces`,
`--out`, and `--observed` select the task, trace, patch, and observed-session
directories if you keep them outside the repository defaults. Run the command from the repository root so
Docker image paths and default directories resolve correctly.
