# APG data formats

APG keeps execution evidence and evaluation findings separately. This page describes the current on-disk records; the Go structs and validators are the exact format definitions.

| Record | Location | Source |
| --- | --- | --- |
| Controlled trace | `traces/<run-id>.json` | `internal/trace/trace.go` |
| Controlled event journal | `traces/<run-id>.events.jsonl` | `internal/eventstore/eventstore.go` |
| Dashboard job | `traces/jobs/<job-id>.json` | `cmd/apg/web_jobs.go` |
| Frozen output and patch | `out/<run-id>/snapshot/`, `out/<run-id>/*.patch` | Native runner |
| Evaluation manifest and findings | `out/<run-id>/evaluation-manifest.json`, `out/<run-id>/evaluations/` | `cmd/apg/evaluation_records.go` |
| Observed session evidence | `observed/` | Claude Code project hooks |

These directories are ignored by Git. With a remote worker, the web server
stores uploaded evidence in its own `traces/` and `out/` directories. Treat
them as potentially sensitive project data.

## Worker job contract

`traces/jobs/<job-id>.json` uses `schema_version: 1`. It records the task ID,
task fingerprint (`task_version`), checker hash (`check_sha256`), native agent
settings (name, mode, auth, model, and applicable cost cap), state, timestamps,
worker claim ID, lease and attempt deadlines, attempt count and limit, run ID,
previous attempt references, last accepted event sequence, and whether a final
result was committed,
cancellation request, error, and artifact SHA-256 hashes and byte counts.
States are `queued`, `running`, `complete`, `error`, and `interrupted`. A worker
must claim a queued job, renew its 30-second lease, and present that claim for
every event, artifact, and final result. A stale or timed-out claim cannot
publish a result. The server commits one terminal result per job; replaying
the same completion returns that result. Event sequence numbers and event
identity let the worker replay an upload after an uncertain response without
appending it twice. The web server is the single
writer of job records, and atomically replaces each record on disk.

The server requeues an expired claim on its recovery timer or at startup. It
ends the job with an error after three expired attempts. A restarted worker
may repeat execution,
but it cannot create a second committed result for the same job. Partial
events and artifacts remain available even when no final trace exists. A trace
uploaded before completion remains attempt evidence and is not listed as a
committed run. Older
dashboard jobs with no schema version retain their previous recovery behavior.

## Controlled trace

The final trace uses `schema_version: 1` and records the run and task IDs, start and end times, exit reason, verdict, deciding check, check runs, commands, agent steps, and patch review gate. Optional `external_agent` fields identify the external CLI, configuration, image IDs, reported items, available usage, and errors. Codex reports token usage but no cost estimate; Claude Code reports a cost estimate but no comparable token total. `events_path` points to the incremental journal when present. Built-in loop budget and prompt fields apply to built-in runs; external metrics live under `external_agent` and have different meanings.

`trace.Decode` strictly validates the schema. Older v0 course traces remain in `evidence/traces/`; `apg show` displays only their header. The current schema does not turn an observed session into a controlled trace.

## Event journal

Each JSONL event uses event schema version 2. It has `id`, `stream_id`, `source`, `time`, `type`, and JSON `data`; optional `parent_id` links related events and `seq` orders records within a stream. Each append is synchronized to disk. If a process stops mid-write, the next append removes only an incomplete trailing line. A crashed run can therefore retain complete earlier events even without a final trace. Controlled and observed producers use the same event store, with distinct streams and sources.

## Independent findings

A native run retains its frozen output and a manifest with the task ID, task and task-set versions, output fingerprint, source, and capture time. An evaluation finding records the evaluator and checker versions, evaluator image, check outcome, verdict or error, and whether it is the original finding. `apg recheck` adds a new finding without changing the original trace or result. An eligible observed capture can receive a finding labeled `source: observed`; that finding checks frozen files and does not imply APG controlled the session.

A trace verdict is only the result of its configured task check. A missing final check or incomplete observed capture must not be reported as a passing run. See [product behavior](product-overview.md) and [native evidence](native-claude-code.md#evidence).
