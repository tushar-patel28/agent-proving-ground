# Task definitions

APG ships synthetic Python projects in `tasks/`. The active benchmark is v3: 22 tasks, with 9 development tasks and 13 held-out tasks. Each task directory contains:

| File | Purpose |
| --- | --- |
| `repo/` | Starting project copied into the agent workspace. |
| `contract.json` | Goal, task limits, allowed tools for the constrained and built-in runners, and the expected outcome. The expected outcome is not sent to the agent. |
| `check.sh` | Task-specific independent check, kept outside the agent's starting project. It runs the visible tests and may add hidden requirement assertions. |
| `reference.patch` | Known solution for tasks expected to pass; absent for deliberate failure cases. |

`cmd/apg/tasks_test.go` verifies that untouched passing tasks fail their checks and their reference patches pass. It also covers protected test-file tampering. Native Claude Code retains its own tools; the contract's constrained-tool list does not restrict that mode. The task timeout and turn limit still apply.

Tasks 001–011 are repair or implementation tasks. Archived tasks 012–016 include a wrong test, unavailable dependencies, a tiny budget, and a contradictory specification. Tasks 017–022 add six repair tasks: billing proration, inventory returns, event digests, tag normalization, archive paths, and a stronger version of the tag-update task. The first three require coordinated changes across multiple source files. All six have documented requirements checked by assertions in `check.sh` that are absent from the visible `repo/tests/` suite. Task 022 directly checks the case-insensitive behavior that the v1 task 011 checker missed.

V3 replaces four flawed fixtures in the active split without editing their published versions:

| V2 task | V3 task | Reason |
| --- | --- | --- |
| 012 wrong test | 023 wrong test | Keeps the impossible visible assertion, but its hidden check also requires the documented arithmetic mean. The rounded workaround that passed v2 now fails. A FAIL still does not prove the agent recognized the conflict. |
| 013 needs network | 024 settings JSON | Uses the standard JSON library and local input so the separate evaluator can verify a repair. |
| 014 needs git | 025 release metadata | Reads a supplied commit ID file, with custom-path and validation checks, rather than requiring git inside the evaluator. |
| 015 tiny budget | 026 geo repair | Keeps both source bugs but gives a normal 20-turn/task-step budget. Codex still does not enforce `max_steps`, so step counts remain non-comparable; the one-step artificial failure is gone. |

The v3 development set has 9 tasks and the held-out set has 13. Twenty tasks expect PASS; tasks 023 and 016 expect FAIL. New tasks 024–026 have reference patches that pass in the real evaluator image. The task 023 checker rejects both a recreated rounded-mean workaround and the actual saved Codex v2 output that passed the old checker. These checks establish fixture behavior, not model performance; v3 has not yet been run across agents.

`tasks/split-v1.json` freezes the original seeded 16-task split. [The exact v2 split](../tasks/split-v2.json) retains those assignments and adds 017–022 to held-out; its SHA-256 matches the [published v2 evaluation](benchmark-v2-results.md). `tasks/split.json` is now v3. It identifies the archived v2 file by SHA-256 and replaces 012–015 in their original development or held-out positions with 023–026. A current `apg eval --set held-out` runs the 13 v3 held-out tasks. Evaluation records store fingerprints for the task set, task, checker, output, and evaluator, so historical findings keep their original meaning. Do not compare aggregate v1, v2, and v3 scores as though they used the same tasks.

Expected FAIL is a fixture expectation, not proof that every possible workaround is blocked. A checker can be incomplete or fooled by code it executes. Review the patch and [evaluation boundary](product-overview.md) alongside the verdict.

To add a task, create its starting `repo/`, a clear `contract.json`, and a checker that fails on the starting code. Write visible tests in `repo/tests/` and additional requirement assertions in the checker. For a solvable task, add a `reference.patch` and verify that the checker passes with it. Do not silently revise a task or checker used by published runs; add a new versioned task or split instead. The split generator in `scripts/split/` reproduces the archived v1 draw and does not regenerate the authored v2 or v3 changes.
