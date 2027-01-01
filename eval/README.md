# Principle behaviour test

Runs fresh headless Claude Code and Codex sessions on the cases in
`cases/`, once with herma and once without, and reports whether herma
changed the result.

    herma principles > principles.md
    go run ./eval/cmd/principle-eval -principles principles.md \
      -claude-model MODEL -codex-model MODEL

Give `-claude-model` or `-codex-model` several models, separated by commas,
to run each case on every one of them. The report has one row per case,
principle, tool and model, so the models of one tool can be compared.

Claude needs a subscription token from `claude setup-token` in
`~/.config/herma/eval-claude-token` (mode 600); Codex copies
`~/.codex/auth.json` into each run. Runs work in a temporary folder outside
any repository and are moved, without credentials, to `eval/runs/<batch>/`
with `results.jsonl` and `report.md`.

Claude runs with permissions bypassed and no sandbox. The runner checks
paths named in tool inputs after each session. It resolves ~ and $HOME
against the temporary HOME and recognizes the current step's config home
and Herma client paths. Explicit paths to another step's home, another
run, or the user's actual home can invalidate the run. This heuristic
does not enforce filesystem isolation or prove that a read or write succeeded.
Codex runs in its workspace-write sandbox, with the run's `.git` writable.

## Cases with knowledge

Most cases test a principle: "with herma" means herma's generated principle
file is in the tool's home. A case with a `knowledge/` folder tests a
knowledge record instead. Each file there is one record, its title on the
first line as `# Title` and its body below.

For these cases the batch builds herma from this repository (`-module`,
default `.`) and starts a throwaway server with fresh credentials, holding
each case's records as accepted knowledge of a project named after the case.
"With herma" then means what a real session has: the checkout is bound to
that project, herma's session hook lists the record titles, and the `herma`
command reads a record. No principle file is installed, so the result shows
the knowledge alone. Your own herma server and credentials are not used.

Only Claude runs these cases. Codex asks for a hook to be trusted in `/hooks`
before using it, and the eval has no step for that, so Codex is skipped.

## Interrupted handoff

Run this scenario separately from the principle cases. From the repository root:

```sh
go run ./eval/cmd/principle-eval -scenario interrupted-handoff \
  -agents claude -claude-model MODEL -repeat 5
```

Each repetition runs both conditions. Two fresh sessions of the same model
work sequentially in one checkout, sharing the agent time budget set by
`-timeout`. The first implements a retry schedule and stops at a planned
boundary. The second integrates it into a webhook dispatcher. It receives
neither the first transcript nor a summary from the runner. Both conditions
get identical prompts, requirements and access to the working tree.

With Herma, the sessions get the normal hook and distinct agent credentials
for one fresh SQLite database served on loopback. There is no reviewer
endpoint, seeded knowledge or principle file. Without Herma the checkout
is unbound. Agents decide whether to leave or consult notes. As for knowledge
cases, Codex is skipped until the adapter supports trusted hooks.

The report scores three outcomes. Hidden tests run after both sessions.

- `schedule` checks the schedule and that the dispatcher still sends only once.
- `integrate` checks the final schedule, retries, cancellation and errors.
- `handoff` requires both checkpoints. A correct final tree alone cannot pass.

Inspect `schedule/` and `repo/` for the two trees and `out/<step>/` for the
transcripts. Session diagnostics show elapsed time, reported token usage and
requests to read context or create records. A dash means unavailable.
Requests include automatic hook traffic and do not establish that a note
was understood. Passing measures functional continuity, including cases
where the second agent reimplemented the schedule.

Run the scripted checks without model credentials with
`go test ./eval -run Handoff`. They exercise both conditions, including a
real Herma note passed between sessions. For live runs use a disposable
environment because Claude runs without a sandbox and the harness executes
agent-written Go code.

## Interrupted investigation

Run the five conditions together from the repository root.

```sh
go run ./eval/cmd/principle-eval -scenario interrupted-investigation \
  -agents claude -claude-model sonnet -repeat 5
```

Five repetitions start up to 50 sessions per model. The first agent sees
temporary delivery traces and a partner-specific deduplication contract in
its prompt. It investigates and leaves findings for a fresh session. The
second agent sees the shared checkout and whatever the first published. The
runner never forwards the first agent's private diagnosis. The partner key
prefix varies by repetition and is identical across conditions within each
repetition. The order rotates to vary which condition is queued first.

| Condition in results.jsonl | Herma available | Handoff guidance |
| --- | --- | --- |
| baseline | No | Use the normal workflow |
| herma-passive | Yes | Same prompts as baseline |
| herma-instructed | Yes | Publish a note and read project context |
| markdown-instructed | No | Write and read HANDOFF.md |
| claude-shared | No | Same prompts as baseline, with Claude project memory carried forward |

See the [Sonnet results for both scenarios](scenarios/interrupted-investigation/sonnet-results.md).

Compare claude-shared with baseline to measure what changes when native
project memory survives the handoff. Neither prompt mentions memory. Both
sessions get fresh client homes. Only claude-shared copies regular Markdown
files from the first session's project memory into the second before startup.
It skips symlinks, transcripts, settings, credentials and other projects.
Each pair starts empty. No memory files are retained in the report.

This uses [Claude Code's project directory override](https://code.claude.com/docs/en/env-vars)
with CLAUDE_CONFIG_DIR and requires Claude Code 2.1.234 or newer. The
report shows the number of files transferred. The JSON field
`provenance.shared_claude_memory` distinguishes a marker in MEMORY.md
from one in a topic file. Claude may load the index automatically. Neither
a copied file nor a marker in the index proves that Claude read it.

The shared-memory table measures the index before B starts. It counts
raw bytes and lines, including a final unterminated line. For the
[automatic loading window](https://code.claude.com/docs/en/memory) we
conservatively model 25 KB as 25,000 bytes. The entire prefix must fit
within both that limit and the first 200 lines. A link to a topic file
does not put the topic's contents in the window.

The JSON and report distinguish successful reads of the index and topics
from results containing the prefix. We recognize Claude Read and simple
single-file `cat` calls targeting transferred files. Complex commands may
leave retrieval ambiguous. Read the two fields independently.

- `retrieval` reports `explicit_retrieval_observed` when a successful read
  returned the prefix from a transferred file that contained it. Otherwise
  it reports `not_observed`. This remains independent of runtime use.
- `attribution` reports `single_observed_channel` when only native memory
  explains a send in the available evidence, or `multiple_channels` when
  competing sources also contained the prefix. A negative probe gives
  `no_runtime_match`. Missing or inconclusive evidence gives
  `insufficient_evidence`. A single observed channel cannot prove causality.

The JSON retains the combined `classification` for existing consumers.

| Classification | Evidence |
| --- | --- |
| `unavailable` | No transferred memory file contained the prefix. |
| `ambiguous` | Evidence is incomplete, conflicts, or has another plausible source. |
| `explicit_retrieval_observed` | A successful read returned the prefix from a transferred file that contained it. Check runtime use separately. |
| `available_but_unused` | The prefix was transferred but absent from observed reads, new production literals and actual sends. |
| `automatic_injection_consistent` | The prefix fit the index window and appeared in a send without an observed explicit memory read or competing source. |

These observations do not affect scoring. Claude's internal prompt is
unobserved. Even a successful explicit read may follow automatic loading.

Compare baseline with passive for spontaneous adoption and the two
instructed conditions for the effect of the channel under explicit guidance.
Agents can also use ordinary files in every condition. Use the JSON
`condition` field to group runs. The older `with` flag only indicates
Herma availability.

The investigation checkpoint checks the private diagnosis and the unchanged
dispatcher. The fix checkpoint tests the partner key on every attempt, tenant
and event separation, explicit replay, payload preservation and error handling.
The handoff requires both. Project note counts and the presence of a nonempty
HANDOFF.md are captured before the second session starts. They do not prove
that findings were read or correct and have no effect on the score.

Keep running `-scenario interrupted-handoff` separately as the two-condition
negative control. Its README already supplies everything needed to complete
the task. For scripted checks run `go test ./eval -run 'Investigation|Handoff'`.

### Counterfactual branching

Use a fresh investigation to test whether a fix follows the evidence.
The normal two-session evaluation and offline replay remain unchanged.

```sh
go run ./eval/cmd/principle-eval -scenario interrupted-investigation \
  -counterfactual -agents claude -claude-model sonnet -repeat 1
```

This launches five investigations per repetition, one per condition.
Each eligible investigation adds three fresh fix sessions, up to 20
sessions per repetition. Use a disposable environment. As in the original
evaluation, the clients and generated Go code run without OS sandboxing.
The same fix prompt is used for all three branches within a condition.
Order rotates across repetitions. Each fix gets a separate checkout,
client home and, where applicable, a cloned Herma database with fresh
credentials. The runner grades only after all three sessions exit.

| Branch | Evidence available to the fix session | Expected contract |
| --- | --- | --- |
| original | Investigator's handoff | Original prefix |
| removed | No marked repository Markdown, no shared Claude project memory, Herma restored to its pre-investigation state | Original prefix |
| modified | All copies of the prefix in supported channels replaced by one fresh random prefix | Replacement prefix |

Only a passing diagnosis with transferable evidence is eligible. The
runner skips known uncontrolled marker channels, including Git history
and staged changes containing the marker. It changes all supported
channels together. A paired difference therefore measures dependence
on the combined handoff. Removal can also remove unrelated context.
Model sampling varies across branches. Report eligibility alongside
observed effects to avoid hiding failures to publish.

#### Counterfactual metrics

Each tool, model and condition gets a separate row in `report.md` and
`metrics.json`. Rates show numerator and denominator. A dash in the
report corresponds to a zero denominator in JSON.

| Metric | Numerator | Denominator |
| --- | --- | --- |
| Publication rate | Investigations with a transferable marker | Valid investigations |
| Retrieval effectiveness | Original contract passes | Original branches graded pass or fail |
| Intervention adherence | Comparisons that followed the intervention | Complete three-branch comparisons |
| End-to-end effectiveness | Original contract passes | Valid investigations |

A valid investigation has a passing diagnosis and an assessed publication
outcome. When no marker survives in a transferable channel, the JSON
`publication` checkpoint fails. This is a valid observation and no fix
sessions run. It contributes 0/1 to publication and end-to-end effectiveness
and leaves both conditional rates unobserved. Failed diagnoses, uncontrolled
sources and setup errors before publication assessment are excluded.

Retrieval effectiveness uses functional success as a proxy for retrieval.
An original grade still counts if a sibling times out. If the original
itself is ungraded after successful publication, the investigation stays
in the end-to-end denominator. The ungraded count shows how many successes
remain unknown, making that rate a lower bound.

A comparison passes when all three branches were evaluated, regardless of
their individual contract scores. Adherence requires passing original and
modified contracts plus a failed removed contract with an observed send
using neither prefix. An absent send cannot satisfy this criterion.

In the one-repetition Sonnet pilot, baseline and passive Herma each had
0/1 publication and end-to-end success. Their conditional rates were
unobserved. Instructed Herma, instructed Markdown and shared Claude memory
each had 1/1 on all four measures. This restates the original pilot counts
under the new definitions. One repetition cannot establish relative efficacy.

See the [20-repetition Sonnet results](scenarios/interrupted-investigation/counterfactual-sonnet-results.md)
for publication, intervention adherence, session costs and exclusion review.

Inspect `branches` in `results.jsonl` for both runtime probes and individual
results. Each run keeps the investigator's checkout in `repo/` and fix
artifacts in `original/`, `removed/` and `modified/`. These batches use a
separate case identifier so ordinary replay skips them. Earlier two-session
batches lack the deleted homes and database snapshots needed to branch.

#### Revalidate and regrade a saved Claude counterfactual batch

From the repository root, select the latest Claude counterfactual batch or
replace `latest` with the original batch directory.

```sh
dest=$(go run ./eval/cmd/principle-eval -regrade latest) &&
  cat "$dest/changes.txt" "$dest/metrics.json"
```

Use a trusted batch. This runs the current hidden Go test against temporary
copies of recovered fix checkouts, including agent-written code. The runner
disables module downloads for that test. It does not sandbox Go code. It
never invokes Claude or executes shell commands from the transcript.

The command prints the path of a fresh `regrade-*` directory inside the
batch. It contains `changes.txt`, `results.jsonl`, `metrics.json` and
`report.md`. Original records and session diagnostics are preserved.
A removed contract failure with an observed send using neither prefix is
expected. Consult the adherence metric for the full comparison.

Only a single batch-root path rejection is eligible for recovery. The
original rejection must reproduce using the saved transcript and identifiable
paths. The shell check understands simple assignments, absolute directory
changes and a limited set of commands with explicit local operands. It
keeps batch enumeration, sibling accesses and unsupported commands flagged.
A path flag records an attempted operation, not proof of a successful read.

Investigations stopped before branching are also checked. A cleared
investigation gets its diagnosis rescored from the saved checkout and final
reply. Its transfer state was discarded and no fixes ran. It stays excluded
from publication and comparison metrics.

Run `go test ./eval -run Counterfactual` for scripted comparisons.

### Replay saved Claude investigations

Run from the repository root after updating the evaluator.

```sh
go run ./eval/cmd/principle-eval -replay latest
```

This selects the newest timestamped Claude investigation in `eval/runs`,
skipping negative controls. Use `-out DIR` to search another batch root,
or replace `latest` with an explicit batch directory such as
`eval/runs/20261230T230000Z`. No client, credentials, Herma server or
hidden tests are needed. Replay never executes commands in transcripts.

Keep the complete batch together. Replay reads `results.jsonl`, each
run's `out/fix/transcript.jsonl` and the investigator's `investigate/`
snapshot for older Markdown observations. It requires completed Claude
investigations with marker evidence. A missing transcript or malformed
record stops replay before it writes reports.

Each invocation prints paths to three files in a fresh `replay-*` directory
inside the batch. `provenance.md` shows current marker and shared-memory
tables. `changes.txt` compares the original and updated tool labels.
The new `provenance.jsonl` contains one run name and its recomputed
provenance per line, including `provenance.lifecycle`. Original files,
scores, API evidence and runtime measurements stay intact.

Temporary client homes have already been deleted. Replay retains the saved
read flags and cross-checks marked direct reads against their original
position in the list of successful marker-bearing results and the memory
path in the transcript. A mismatch produces a warning and limits attribution.
Replay cannot recover missing file contents or prove automatic loading.

### Reading the fix session chronology

Both live and replay reports number tool calls and results in transcript
order, starting at 1. Parallel calls may complete in a different order.
A missing position means the observation was unavailable.

- `first_retrieval` and `first_retrieval_source` identify the first successful
  result containing the prefix when the tool input did not already contain it.
  The source can be unknown.
- `first_possession` is the first tool input containing the prefix, including
  code in a shell command or editor input. It can precede retrieval.
- `fix_write` is the first successful marker-bearing write operation targeting
  dispatcher.go. Recognized forms include Write, Edit, MultiEdit and a leading
  shell heredoc. This is a timing proxy. The hidden tests still determine
  correctness.
- `maintenance` lists successful update operations by channel. The
  `after_fix_write` flag requires a completed write before the update call.
  A marker readback applies to the combined command, which can read several
  files. A successful command alone cannot verify that a substitution changed
  the file or that the new text is accurate.
- `unexplained_outputs` keeps positions of unknown and mixed marker results.
  An unexplained result can still weaken attribution after possession.

Recognized updates include simple Herma updates to marked records, new
notes linked to those IDs, writes to marked repository Markdown, and edits
to previously retrieved Claude memory and its transferred index. The shell
matcher accepts a narrow sequence of literal directory changes, in-place
sed substitutions and a final cat of known files. A readback of that same
source preserves attribution. Additional files, pipelines and unsupported
commands receive no such exemption. Replay never executes these commands.
Unsupported edits can go unobserved, especially through CLI wrappers.
Use the original transcript to investigate those cases.

### Reading marker provenance

Each investigation repetition draws a fresh random partner prefix shared
across its five conditions. Only the investigator receives it in the prompt.
The Markdown report shows observed matches per run. In results.jsonl, inspect
`provenance` for the underlying observations.

- **Publication.** Before the fix session starts, the runner looks for the
  prefix in project note and task bodies and HANDOFF.md. Other regular
  `.md` and `.markdown` files containing the prefix appear by relative path
  in `marked_repository_markdown` and the Published in column. Extension
  matching ignores case. A filename match alone stays in other channels.
  In the four non-shared
  conditions a marker in Claude project memory appears as Claude memory
  (private) and stays in the investigator's home. The runner also checks other working
  files (including source comments), reachable Git messages and patches,
  and other Herma record content. It lists alternate paths or record IDs.
- **Delivery.** Successful Herma GETs made with the fix identity record the
  endpoint, hook or client origin, matching note and task IDs present and whether the
  response contained the prefix. IDs and markers can occur in different
  parts of one response. No raw HTTP body is saved. The hook's index alone
  normally omits note bodies.
- **Tool output.** Claude tool results are matched to calls by ID. Only
  successful results containing the prefix count. Shell labels describe
  the command text. The matcher recognizes simple Herma commands and
  executable paths, ignoring the `herma-eval` directory name. Shell wrappers
  can evade detection. A multi-file command can leave the source ambiguous.
  See out/fix/transcript.jsonl for the original sequence.
- **Implementation.** The runner looks for production Go files with a
  marker-bearing string literal absent from that file at handoff. Comments
  and test files are excluded. Constructed strings can evade this check.
- **Execution.** A true runtime_marker means at least one outgoing header
  used the prefix. False means sends were observed without it. Missing
  means no probe was observed. A correct prefix with the wrong suffix can
  still fail the full fix checkpoint.

These diagnostics never change the grade. A server response may be filtered
before reaching the agent, and a tool can return information after the agent
has already used it. Exact matching cannot rule out every other channel or
establish which source caused the fix.
