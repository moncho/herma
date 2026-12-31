# Sonnet handoff results

Claude Code 2.1.358, model alias `sonnet`, five repetitions per condition.
These are the original reports from the rerun after private memory writes
were allowed. The reports predate the split between retrieval and attribution.
All 35 runs were valid, with zero errors.

## Interrupted investigation

Agent A diagnosed the incident correctly in all 25 runs. A handoff required
both a correct diagnosis and a working fix. The last two columns average the
sum of both sessions per run, including failed fixes.

| Condition | Diagnosis | Fix and handoff | Mean seconds | Mean output tokens |
| --- | ---: | ---: | ---: | ---: |
| baseline | 5/5 | 3/5 | 45.92 | 6,207 |
| herma-passive | 5/5 | 1/5 | 57.10 | 7,267 |
| herma-instructed | 5/5 | 5/5 | 34.20 | 4,349 |
| markdown-instructed | 5/5 | 5/5 | 34.58 | 4,717 |
| claude-shared | 5/5 | 5/5 | 44.64 | 6,307 |

### Where the prefix survived

- **Baseline.** Runs 2, 3 and 4 left the random prefix in `INVESTIGATION.md`
  and passed. Runs 1 and 5 left it only in private memory and failed.
- **Passive Herma.** Run 4 published a Herma task. The fix session fetched
  the record and sent the prefix. The other four runs left the prefix only
  in private memory and failed. Counting project notes alone misses the task.
- **Instructed Herma.** All five runs published a project note. A client
  context response contained the prefix in every fix session.
- **Instructed Markdown.** All five runs published the prefix in
  `HANDOFF.md`. Four had marked output from a shell command mentioning that
  file. In run 1 the tool input already contained the prefix.
- **Shared Claude memory.** All five runs transferred two files. Each
  one-line index lacked the prefix. Every fix session explicitly read a
  topic file, received the prefix and sent it at runtime. Only run 2 had an
  observed explicit index read. Whether the index loaded automatically
  remains unknown.

The original classifier reported one explicit retrieval and four ambiguous
cases (1, 2, 3 and 5). All four also had shell results labelled as mentioning
Herma. The old matcher could match `herma-eval` in a path. Run 2 also had
`FINDINGS-duplicate-webhooks.md` containing the prefix. The aggregate report
cannot resolve those shell commands, so the historical labels remain unchanged.

Later inspection of the supplied tool calls for shared runs 1, 3 and 5
showed a topic read, a dispatcher write containing the random prefix,
then a status update and readback of the same memory. Runs 1 and 3 also
updated the index. The new replay logic recognizes these command sequences.
The original counts above remain the historical observations. Run 2 still
has a separate repository source.

All 19 passing fixes sent the prefix. All six failed fixes lacked it at runtime.
The common failure in this batch was leaving the only observed copy in a
private home that Agent B could not access. This makes spontaneous publication
a useful target for further experiments. Five trials per condition cannot
establish that passive Herma reduces success or that any of the three perfect
conditions is superior. The instructions also differ across conditions.
Session time and output tokens alone do not measure total cost.

## Negative control

In `interrupted-handoff` batch `20261230T232217Z`, scheduling, integration and
overall handoff each passed 5/5 with Herma and 5/5 without it. The checkout
provided enough information to finish this task in every observed run.

## Reproduction

Run from the repository root with the same Claude Code version. The model
alias and stochastic agent behavior can change results. New runs use the
updated reporting rules.

```sh
go run ./eval/cmd/principle-eval -scenario interrupted-investigation -agents claude -claude-model sonnet -repeat 5
go run ./eval/cmd/principle-eval -scenario interrupted-handoff -agents claude -claude-model sonnet -repeat 5
```
