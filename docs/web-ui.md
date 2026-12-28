# Local web UI

The web UI runs on your computer and starts Claude Code native-container
experiments using the existing university login. It shows live native tool
activity, the exported patch, and the result from APG's separate evaluator.
It can also observe Claude Code sessions you start in connected local projects.

From the repository root:

```sh
go build -o bin/apg ./cmd/apg
./bin/apg web
```

Open [http://127.0.0.1:8765/](http://127.0.0.1:8765/). Choose a task and
select **Start experiment**. You can leave the page open while the run finishes.
Controlled experiments require the [native Claude Code setup](native-claude-code.md#setup-and-university-login)
and Docker Desktop. Connecting a project for observation does not require
those containers or the APG container login.
Recent native runs already stored under `traces/` appear in the sidebar. The
**Activity** tab shows observed Claude Code tool calls and results; **Changes**
shows the pending patch; **Evaluation** shows the independent checker outcome.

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
To stop observing that project, remove the APG `observe-hook` handlers from
`.claude/settings.local.json`. Previously recorded events remain in `observed/`
until you remove them.

An observed session is **not isolated or independently evaluated** by APG. Its
Changes tab shows the project's current tracked-file diff, which can include
edits by you or other processes; untracked files are omitted. It has no PASS/FAIL
verdict. Hook tool input and response text are stored locally, truncated at
8 KiB per field. Common Anthropic and GitHub token formats are redacted, but
this is not a general secret scanner. Do not share `observed/` without review.

The server binds only to `127.0.0.1` and accepts experiment requests only from
its own page. It runs one experiment at a time. Stop it with Ctrl-C. The login
remains in the `apg-claude-login` Docker volume, and the page never requests or
displays credentials. The cost field is Claude Code's estimated USD cap, which
can overshoot and is not a billing guarantee. APG saves a pending patch for
review; starting a run does not apply it to this repository.

Use `./bin/apg web --port 9000` for another local port. `--tasks`, `--traces`,
`--out`, and `--observed` select the task, trace, patch, and observed-session
directories if you keep them outside the repository defaults. Run the command from the repository root so
Docker image paths and default directories resolve correctly.
