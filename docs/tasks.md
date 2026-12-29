# Task definitions

APG ships synthetic Python projects in `tasks/`. The active benchmark is v2: 22 tasks, with 9 development tasks and 13 held-out tasks. Each task directory contains:

| File | Purpose |
| --- | --- |
| `repo/` | Starting project copied into the agent workspace. |
| `contract.json` | Goal, task limits, allowed tools for the constrained and built-in runners, and the expected outcome. The expected outcome is not sent to the agent. |
| `check.sh` | Task-specific independent check, kept outside the agent's starting project. It runs the visible tests and may add hidden requirement assertions. |
| `reference.patch` | Known solution for tasks expected to pass; absent for deliberate failure cases. |

`cmd/apg/tasks_test.go` verifies that untouched passing tasks fail their checks and their reference patches pass. It also covers protected test-file tampering. Native Claude Code retains its own tools; the contract's constrained-tool list does not restrict that mode. The task timeout and turn limit still apply.

Tasks 001–011 are repair or implementation tasks. Tasks 012–016 exercise cases such as a wrong test, unavailable dependencies, a tiny budget, and a contradictory specification. Tasks 017–022 add six repair tasks: billing proration, inventory returns, event digests, tag normalization, archive paths, and a stronger version of the tag-update task. The first three require coordinated changes across multiple source files. All six have documented requirements checked by assertions in `check.sh` that are absent from the visible `repo/tests/` suite. Task 022 directly checks the case-insensitive behavior that the v1 task 011 checker missed. A test in `cmd/apg/tasks_test.go` confirms a plausible partial fix passes its visible tests and fails the independent check.

`tasks/split-v1.json` freezes the original seeded 16-task split. `tasks/split.json` is the active v2 split: it retains every v1 assignment and adds 017–022 to held-out before model runs. Its `base_split_sha256` points to the exact v1 file. A current `apg eval --set held-out` runs 13 tasks; the [published seven-task experiment](experiments.md) used v1, while the [Claude Code and Codex report](benchmark-v2-results.md) covers all 22 v2 tasks. Evaluation records store fingerprints for the task set, task, checker, output, and evaluator, so historical findings keep their original meaning when the active split grows. Do not compare aggregate v1 and v2 scores as though they used the same task set.

Expected FAIL is a fixture expectation, not proof that every possible workaround is blocked. A checker can be incomplete or fooled by code it executes. Review the patch and [evaluation boundary](product-overview.md) alongside the verdict.

To add a task, create its starting `repo/`, a clear `contract.json`, and a checker that fails on the starting code. Write visible tests in `repo/tests/` and additional requirement assertions in the checker. For a solvable task, add a `reference.patch` and verify that the checker passes with it. Do not silently revise a task or checker used by published runs; add a new versioned task or split instead. The split generator in `scripts/split/` reproduces the archived v1 draw and does not regenerate the authored v2 extension.
