# Native Claude Code held-out evaluation

This report compares Claude Code configurations on the seven tasks in `tasks/split.json` marked `held_out`. The task set contains four repair tasks and three deliberate failure cases. APG runs each task in a fresh native Claude Code container, freezes the resulting workspace, and checks it in a separate container. The original task checker determines PASS or FAIL; Claude Code's own completion message does not.

## Method

Run from a clean commit with the same images, task set, authentication mode, permission mode, and estimated cost cap for both sides. Change only the requested model. Each `apg eval` run writes a JSONL record to `results/eval-log.jsonl` and a controlled trace for each task. `apg compare` checks those traces against the log before calculating per-task and total differences.

```sh
go build -o bin/apg ./cmd/apg
./bin/apg eval --set held-out --held-out-ok --agent claude-code --claude-mode native --claude-auth login --claude-model haiku
./bin/apg eval --set held-out --held-out-ok --agent claude-code --claude-mode native --claude-auth login --claude-model sonnet
./bin/apg compare <haiku-eval-id> <sonnet-eval-id>
```

`--runs 1` is the default. A single run per task and configuration is a small case study, not a statistically reliable ranking. Claude Code's reported USD amount is an estimate under a subscription login, not a bill. Native tool calls are not the built-in runner's model steps, and the native trace does not contain comparable token totals. An expected-FAIL task that passes needs patch review; a FAIL can reflect a weak task, a model choice, a turn limit, or a genuine inability to meet the task. Review traces and patches before interpreting the aggregate counts.

## Results

The live run IDs, comparison, unexpected outcomes, and evidence review will be recorded here after the experiments finish.
