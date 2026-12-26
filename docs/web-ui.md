# Local web UI

The web UI runs on your computer and starts Claude Code native-container
experiments using the existing university login. It shows live native tool
activity, the exported patch, and the result from APG's separate evaluator.

From the repository root, after completing the [native Claude Code setup](native-claude-code.md):

```sh
go build -o bin/apg ./cmd/apg
./bin/apg web
```

Open [http://127.0.0.1:8765/](http://127.0.0.1:8765/). Choose a task and
select **Start experiment**. You can leave the page open while the run finishes.
Recent native runs already stored under `traces/` appear in the sidebar. The
**Activity** tab shows observed Claude Code tool calls and results; **Changes**
shows the pending patch; **Evaluation** shows the independent checker outcome.

The server binds only to `127.0.0.1` and accepts experiment requests only from
its own page. It runs one experiment at a time. Stop it with Ctrl-C. The login
remains in the `apg-claude-login` Docker volume, and the page never requests or
displays credentials. The cost field is Claude Code's estimated USD cap, which
can overshoot and is not a billing guarantee. APG saves a pending patch for
review; starting a run does not apply it to this repository.

Use `./bin/apg web --port 9000` for another local port. `--tasks`, `--traces`,
and `--out` select the task, trace, and patch directories if you keep them
outside the repository defaults. Run the command from the repository root so
Docker image paths and default directories resolve correctly.
