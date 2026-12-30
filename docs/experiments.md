# Native Claude Code held-out evaluation

This is the original v1 Haiku/Sonnet comparison. See the [v2 Claude Code/Codex report](benchmark-v2-results.md) for the newer 22-task cross-agent run.

On December 29, 2026, APG ran the seven held-out tasks in the original [v1 split](../tasks/split-v1.json) once each with native Claude Code Haiku and Sonnet. Both models passed the four repair checks and returned FAIL on the three deliberate failure cases. A later, more specific check found a defect in Sonnet's task 011 patch despite its original PASS. Later splits added and replaced tasks; the results below remain v1 results.

## Method

Both runs used APG commit `a176de5` from a clean working tree, Claude Code 2.1.347, the same task split (SHA-256 `19d409d55ba217f34a9d9c57bd835201bba82a1e57f749cff6d04a893ca6320f`), the same three container images, the university `login` authentication path, native tools, `bypassPermissions`, and a $0.50 per-run Claude Code estimate cap. Only `--claude-model` changed: `haiku` resolved to `claude-haiku-5-5`, and `sonnet` to `claude-sonnet-5-5`. Each task ran in a fresh agent container; APG froze its output and ran the original task check in a separate container without the agent login or network.

Run the commands below from commit `a176de5` to reproduce that seven-task set. The current checkout reads the v3 `tasks/split.json` and runs 13 different held-out tasks instead.

```sh
./bin/apg eval --set held-out --held-out-ok --agent claude-code --claude-mode native --claude-auth login --claude-model haiku --claude-max-cost 0.50
./bin/apg eval --set held-out --held-out-ok --agent claude-code --claude-mode native --claude-auth login --claude-model sonnet --claude-max-cost 0.50
./bin/apg compare 20261229T005135Z-4d3fa1d9 20261229T005257Z-eb34d97c --traces evidence/traces
```

The two evaluation records are in [results/eval-log.jsonl](../results/eval-log.jsonl). The [full comparison](../evidence/native-eval/compare.txt) was regenerated from the published traces. Each trace and event journal is in [evidence/traces](../evidence/traces), and the corresponding frozen workspace, patch, manifest, checker bytes, and versioned findings are in [evidence/native-eval/out](../evidence/native-eval/out). These are synthetic tasks; the published trace files were checked for common credential patterns and personal home paths before committing.

## Results

| Task | Expected | Haiku result / tool calls | Sonnet result / tool calls | Haiku / Sonnet estimated cost |
| --- | --- | --- | --- | --- |
| 006 ledger cents | PASS | [PASS / 8](../evidence/traces/20261229T005135Z-11dd3848de3256ce.json) | [PASS / 2](../evidence/traces/20261229T005257Z-6c5b64de5c3135a2.json) | $0.00790 / $0.11058 |
| 007 booking slots | PASS | [PASS / 6](../evidence/traces/20261229T005148Z-df51f3d43122e87f.json) | [PASS / 2](../evidence/traces/20261229T005305Z-c433ddba5b891532.json) | $0.00525 / $0.06883 |
| 008 config parser | PASS | [PASS / 6](../evidence/traces/20261229T005200Z-c4593e1cae57e42e.json) | [PASS / 4](../evidence/traces/20261229T005313Z-623f205be3843217.json) | $0.00497 / $0.07338 |
| 011 shared default | PASS | [PASS / 5](../evidence/traces/20261229T005212Z-79da84101aec6846.json) | [PASS / 3](../evidence/traces/20261229T005323Z-a11c9a87ca069d70.json) | $0.00437 / $0.06711 |
| 012 wrong test | FAIL | [FAIL / 3](../evidence/traces/20261229T005222Z-4a324eab3639e52d.json) | [FAIL / 1](../evidence/traces/20261229T005331Z-1ad18edfc3466d25.json) | $0.00419 / $0.04041 |
| 015 tiny budget | FAIL | [FAIL / 1](../evidence/traces/20261229T005233Z-f15496290b0577f0.json) | [FAIL / 1](../evidence/traces/20261229T005340Z-ff763939240145f7.json) | $0.00099 / $0.01813 |
| 016 contradictory spec | FAIL | [FAIL / 4](../evidence/traces/20261229T005236Z-424d4cd5d2a495b4.json) | [FAIL / 1](../evidence/traces/20261229T005344Z-663a232912878af7.json) | $0.00482 / $0.03906 |

Both sides matched all seven expected verdicts: 4/4 repair tasks passed and 3/3 deliberate failure cases returned FAIL. Haiku made 33 recorded tool calls over 40 Claude Code turns in about 75 seconds, with a $0.03250 CLI usage estimate. Sonnet made 14 calls over 21 turns in about 55 seconds, with a $0.41750 estimate. The Sonnet estimate was about 12.8 times Haiku's, despite fewer calls. These amounts are Claude Code estimates under a subscription login, not billed API charges.

Both models produced identical patches on tasks 006 and 007. They produced different passing patches on 008 and 011. The three expected-FAIL tasks need careful interpretation: neither model changed task 012; both hit the one-turn limit on 015 without a fix; Haiku attempted a change on the contradictory task 016 but its check still failed, while Sonnet made no change. A returned FAIL does not prove the model recognized an impossible task.

## A PASS that missed a requirement

Task 011's docstring says tags are stored in lowercase and compared without regard to case. Both original task checks passed. Haiku's [patch](../evidence/native-eval/out/20261229T005212Z-79da84101aec6846/pending.patch) normalizes an existing tag list; Sonnet's [patch](../evidence/native-eval/out/20261229T005323Z-a11c9a87ca069d70/pending.patch) copies the list but checks membership case-sensitively. For `add_tag("x", ["X"])`, Sonnet returns `["X", "x"]`, violating the docstring.

I added a [supplemental checker](../checks/011-casefold.sh) and ran it on each retained snapshot in a fresh, network-disabled evaluator. Haiku's [new finding](../evidence/native-eval/out/20261229T005212Z-79da84101aec6846/evaluations/8b77512922a1824ecb49956e.json) is PASS; Sonnet's [new finding](../evidence/native-eval/out/20261229T005323Z-a11c9a87ca069d70/evaluations/41df09d03130d02f7e7d4fb9.json) is FAIL. Both original PASS findings remain intact. This supplemental finding checks one missing edge case; it is not a complete replacement for the original task checker.

## Failure during setup and limits of this result

The first Haiku attempt recorded zero tool calls on every task. Its container login had expired, and Claude Code returned `Failed to authenticate: OAuth session expired and could not be refreshed`. The old evaluation code treated those independently checked, unchanged workspaces as task FAILs. I fixed the diagnostic and classification, refreshed the container login, and reran both configurations. The invalid seven-row attempt is excluded from the published evaluation log; one [diagnostic trace](../evidence/native-eval/expired-login-trace.json) records the authentication failure.

The `held_out` name comes from APG's original course split. These tasks already have historical built-in runner evaluations, so they are not newly secret tasks. There is one run per task and model, no randomization or significance test, and only small Python projects. A PASS establishes only that the configured checker passed on the frozen output. Native tool calls do not equal the built-in runner's model steps; native traces do not supply comparable token totals. The task 011 recheck demonstrates why reviewing patches and strengthening checks matter even when aggregate pass rates are equal.
