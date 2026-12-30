# APG today

Agent Proving Ground is a local workbench for controlled coding-agent experiments
and observation of sessions launched elsewhere. Claude Code and Codex CLI can
run controlled tasks; observation currently covers Claude Code. The two modes
produce different kinds of evidence.

## Controlled experiments

The dashboard queues a task and a separate worker starts a fresh container for the selected CLI. The worker can run on the same machine or connect from another machine through a private tunnel. The agent keeps its native
tools and works in the task workspace. When it finishes or reaches a limit, APG
freezes and exports the workspace. A separate container receives the snapshot
and runs the task's checker without the agent's login, processes, or network.
APG records a PASS/FAIL result, the CLI's reported items, image IDs, check results, and
a patch. The patch is saved for review; APG does not apply it to this repository.

The task set is made of small synthetic Python projects. A PASS means the
configured check passed on the exported snapshot. It is not a general judgment
of code quality or proof that every requirement was met. APG retains the frozen
output and versioned evaluation findings so a later checker can assess the same
files without changing the original result. See the
[Claude Code](native-claude-code.md) and [Codex CLI](native-codex.md) guides for setup, evidence, and limits.

## Observed sessions

APG can add project-local Claude Code hooks to a project you select in the
dashboard. Those hooks record session boundaries and tool results to local
storage. The dashboard displays the event timeline, changed-file checkpoints,
and a frozen tracked-file diff between session start and end. It does not
launch, isolate, or interrupt the session. An optional independent check can
run afterward only when the capture is complete and matches a selected task's
starting files. This is a check of frozen observed files, not a controlled-run
verdict. The diff can contain work by
a person or another process; untracked file names are compared but their
contents are not shown. Observed sessions therefore have no APG verdict. See the
[web UI guide](web-ui.md#observe-a-project) for connection and data details.

## Evidence and data

| Location | Contents |
|---|---|
| `traces/<run-id>.json` | Final controlled-run trace and check result. |
| `traces/<run-id>.events.jsonl` | Incremental selected events from a controlled run. |
| `traces/jobs/<job-id>.json` | Durable job state, versioned task and checker, worker lease, cancellation request, event position, and artifact checksums. |
| `out/<run-id>/` | Pending or approved patch, frozen output, and versioned evaluations. |
| `observed/` | Locally captured events, frozen tracked-file copies, and optional evaluation findings. |

These directories are ignored by Git. Tool input, tool output, and patches can
contain project content. APG truncates observed tool text and redacts common
token formats, but does not provide general secret detection. Review artifacts
before sharing them. Neither native tool observations nor hooks are a complete
operating-system audit.

The original built-in runner is still supported. Its constrained tools and
execution environment differ from native-container runs, so compare results
only with those differences made explicit. The earlier course reports remain
in Git history.
