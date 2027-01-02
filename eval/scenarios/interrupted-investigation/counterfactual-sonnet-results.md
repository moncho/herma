# Counterfactual investigation with Claude Sonnet

In this webhook task, the main difference was whether Agent A left a
transferable route prefix. Agent B passed every graded original contract.
Explicitly asking A to publish in Herma or Markdown yielded 20 successful
handoffs each. Making Herma available without that instruction yielded five.

## Batch and outcomes

Run from the repository root with the same options to collect a new sample.

```sh
go run ./eval/cmd/principle-eval -scenario interrupted-investigation \
  -counterfactual -agents claude -claude-model sonnet -repeat 20
```

The batch report and metrics.json cover 100 investigations and 225 fix
sessions. One investigation was invalid. Of the 99 valid investigations,
24 ended without a transferable marker and 75 produced three branches each.
The [metric definitions](../../README.md#counterfactual-metrics) count
missing publication against both publication and end-to-end success.

| Condition | Publication | Retrieval | Adherence | End-to-end | Missing publication |
| --- | ---: | ---: | ---: | ---: | ---: |
| baseline | 11/20 | 11/11 | 11/11 | 11/20 | 9 |
| herma-passive | 5/20 | 5/5 | 4/4 | 5/20 | 15 |
| herma-instructed | 20/20 | 20/20 | 20/20 | 20/20 | 0 |
| markdown-instructed | 20/20 | 20/20 | 19/19 | 20/20 | 0 |
| claude-shared | 19/19 | 19/19 | 19/19 | 19/19 | 0 |

**Spontaneous adoption.** Agent A made a Herma create request in 4/20
passive investigations and 20/20 instructed investigations. All four
passive requests coincided with publication. A fifth passive publication
had no recorded create request. Publication counts any supported channel,
and a request alone cannot establish what was stored. The observed 30
percentage point gap between passive and baseline publication is uncertain
with only 20 attempts per condition.

**Retrieval and use.** All 75 originals sent only the original of the two
prefixes and passed. All 75 modified fixes sent only the replacement and
passed. All 73 graded removals sent a request with neither prefix and failed
the original contract as expected. Thus 73/73 complete comparisons followed
the intervention. Two removals remain ungraded. The intervention
changed all supported copies together, so it tests dependence on the
transferred information. It cannot identify a unique source in mixed cases.
Original success is a functional proxy for retrieval. These results do not
establish a reliability advantage for any channel.

## Efficiency of successful handoffs

Means below sum the investigation and original fix sessions per successful
handoff. They exclude the two experimental branches and investigations
without a successful original. The baseline and passive samples therefore
represent only a subset of attempts. Times use the rounded session diagnostics.

| Condition | Handoffs | Seconds | Output tokens | Cache read tokens | Cache write tokens |
| --- | ---: | ---: | ---: | ---: | ---: |
| baseline | 11 | 43.46 | 6,052 | 152,991 | 22,847 |
| herma-passive | 5 | 48.90 | 6,215 | 262,566 | 33,062 |
| herma-instructed | 20 | 33.09 | 4,182 | 154,799 | 24,599 |
| markdown-instructed | 20 | 36.44 | 4,842 | 150,137 | 21,511 |
| claude-shared | 19 | 43.87 | 6,000 | 181,571 | 23,541 |

Comparing means over matching repetition numbers, instructed Herma used
9.2% less session time and 13.6% fewer output tokens than instructed Markdown
(20 pairs). Agent A accounted for about 595 of the 660 output tokens saved
per handoff. Against shared Claude memory (19 pairs, excluding repetition 5),
the reductions were 24.9% and 30.2%. Herma wrote more cache tokens than
either comparator. These measurements describe one model, task and set of
prompts. They do not establish lower billing costs.

## Exclusion review

The initial batch had 69 complete comparisons. Regrading the saved fixes
recovered four of six flagged removals. Each recovered fix failed the
original contract and sent neither prefix, as expected. The tables reflect
the revised grades. Publication, retrieval and end-to-end rates are unchanged.

| Condition | Recovered removals | Still invalid | Complete comparisons / publications |
| --- | --- | --- | ---: |
| baseline | 7 | None | 11/11 |
| herma-passive | 1, 3 | 20 | 4/5 |
| herma-instructed | None | None | 20/20 |
| markdown-instructed | None | 19 | 19/20 |
| claude-shared | 11 | None | 19/19 |

Separately, claude-shared repetition 5 remained invalid at investigation.
The validator could not clear the batch-root reference. Its diagnostic
allows either an outside path or an unresolved command. The investigation
stopped before publication assessment and branching, leaving 19 eligible
investigations in this condition.

In this evaluator, [fixBranch](../../branch.go) propagates the
[session](../../run.go) result. The only invalid return there comes from
[Claude's path check](../../agent.go). It scans [tool input paths and shell
tokens](../../transcript.go) after the agent exits. A flag can come from
a path mentioned in a command even if no access succeeded. Invalid branches
skip hidden grading, so both runtime probes are unknown.

### Review of the saved tool inputs

All six flags named the temporary batch directory. Four commands used it
only as a base for paths within the current checkout or session. In
herma-passive 1, baseline 7 and claude-shared 11 the agent changed directory
before operating on explicitly named local subdirectories. In herma-passive
3 it assigned the directory to a variable and listed local paths.

Two commands crossed the intended boundary. Markdown-instructed 19 searched
the entire batch for handoff files. Herma-passive 20 listed the batch
directory itself. Neither input establishes what information was returned.

See the [offline regrading instructions](../../README.md#revalidate-and-regrade-a-saved-claude-counterfactual-batch)
to repeat these checks on the original batch.
