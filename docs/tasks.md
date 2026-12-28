# Task definitions

APG v1 ships small synthetic Python projects in `tasks/`. Each task directory contains:

| File | Purpose |
| --- | --- |
| `repo/` | Starting project copied into the agent workspace. |
| `contract.json` | Goal, task limits, allowed tools for the constrained and built-in runners, and the expected outcome. The expected outcome is not sent to the agent. |
| `check.sh` | Task-specific independent check, kept outside the agent's starting project. |
| `reference.patch` | Known solution for tasks expected to pass; absent for deliberate failure cases. |

`cmd/apg/tasks_test.go` verifies that untouched passing tasks fail their checks and their reference patches pass. It also covers protected test-file tampering. Native Claude Code retains its own tools; the contract's constrained-tool list does not restrict that mode. The task timeout and turn limit still apply.

Tasks 001–011 are repair or implementation tasks. Tasks 012–016 exercise cases such as a wrong test, unavailable dependencies, a tiny budget, and a contradictory specification. Expected FAIL is a fixture expectation, not proof that every possible workaround is blocked. A checker can be incomplete or fooled by code it executes. Review the patch and [evaluation boundary](product-overview.md) alongside the verdict.

To add a task, create its starting `repo/`, a clear `contract.json`, and a checker that fails on the starting code. For a solvable task, add a `reference.patch` and verify that the checker passes with it. Do not silently revise a task or checker used by published runs; evaluation records fingerprint the task set, task, checker, snapshot, and evaluator so results remain attributable to their versions.
