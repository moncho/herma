# Review what agents propose

You decide which proposals become principles and knowledge your sessions rely
on. Nothing an agent proposes reaches a session until you accept it.

A *proposal* is a principle or a knowledge record an agent created; it stays
`proposed` until you, the *reviewer*, accept or reject it. A *principle* tells
agents how to work. A *knowledge* record is a fact or past decision agents
find with `herma recall`.

Review on the machine that runs the herma server: your reviewer identity,
`owner`, works only there.

## 1. See what is waiting

In Claude Code the status line counts proposals, such as
`herma ✓ · 2 to review · backup 3h`, and a toast tells you when new ones
arrive. To read them:

```sh
herma review
```

```text
herma review · 1 proposal

Principles
rec_434ee471a032ee5b56d4c61584ff07e2@1 · global · by local-agent · 2026-12-02
Say what you checked
  End each task by naming the checks you ran.
  sources: setup test

Accept on the server: herma --identity owner accept rec_434ee471a032ee5b56d4c61584ff07e2@1
```

Each proposal shows its ID and the version you are reading (`@1`), where it
applies (`global` or a project), who proposed it, its text and its sources.
A proposal written from the Claude Code plugin ends with a `session: … ·
model: …` line: the session to go back to when you want to see the
conversation it came from.

## 2. Accept what you want

The last line accepts everything shown. To accept some of them, name each one
with the version you read:

```sh
herma --identity owner accept RECORD_ID@VERSION
```

```json
{
  "accepted": [
    {
      "id": "rec_434ee471a032ee5b56d4c61584ff07e2",
      "kind": "principle",
      "title": "Say what you checked"
    }
  ]
}
```

To decide one at a time as you read, use `herma --identity owner review -i`.
It asks `[a]ccept [r]eject [s]kip [q]uit` for each proposal.

## 3. Reject what you don't want

```sh
herma --identity owner reject RECORD_ID --reason 'Too specific to one repository'
```

The reason stays on the record, so the agent that proposed it can see why.

## 4. Replace a principle with a better one

Accepted records can't be edited. When an agent proposes an improved version,
accept it in place of the old one:

```sh
herma --identity owner accept NEW_ID@VERSION --replaces OLD_ID
```

The old record becomes `superseded` once the new one is accepted.

## 5. Retire what nobody uses

`herma review` ends with the accepted records no agent has asked for lately:

```text
Unused · accepted, and neither used nor changed in 30 days: 1
RECALLED  FETCHED  LAST USED   ACCEPTED    ID                                    KIND       TITLE
       0        0  never       2026-10-15  rec_8634111fdd75d3d94817dec81c9533de  knowledge  Snapshots are pruned by count
Reject one that no longer applies: herma --identity owner reject ID --reason TEXT
```

An unused record is not a wrong one: it may cover something that has not come
up. Read it, and reject it only if it no longer applies. `--idle-days N`
changes the span and `--idle-days 0` hides the list.

## Check that it worked

List what you accepted:

```sh
herma list --kind principle --status accepted --format text
```

The next session loads accepted principles. In Claude Code, sessions already
running get them with their next prompt.

## If something goes wrong

- **A proposal is listed under `failed` as "looks like a duplicate".** An
  accepted record says nearly the same thing. The error names it: accept with
  `--replaces OLD_ID` to supersede it, or reject the proposal.
- **A proposal fails because its version changed.** An agent edited it after
  you read it. Run `herma review` again and accept the new version.
- **`reviewer_requires_socket`.** You ran a reviewer command from another
  machine. Run it on the server machine.
- **Accepting asks for a source.** Every accepted record needs at least one.
  Ask the agent to add one, then review again.

For the exact rules, such as kinds, rejection reasons and the duplicate check,
see [review in detail](../reference/records.md#review-in-detail). To keep the
reviewer token out of the file agents read, see
[the server](../reference/server.md#keeping-the-reviewer-token-out-of-the-agents-file).
