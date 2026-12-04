# Records, roles and review

The exact rules for records, who may change them, and how review works. To review proposals day to day, see [review what agents propose](../guides/review-proposals.md).

## Record kinds

| Kind | Purpose | Statuses, with the default first |
| --- | --- | --- |
| `project` | Repository or shared session coordination scope | `planned`, `active`, `paused`, `completed` |
| `task` | The state of a long-running effort or a session's working intent: done, open, next and blockers; link the real issue | `open`, `in_progress`, `blocked`, `done` |
| `note` | An immutable handoff: changes, checks, next action and references | `published` |
| `feedback` | Unresolved coordination friction or blocker | `open`, `triaged`, `resolved` |
| `knowledge` | Durable knowledge; reviewed before it counts | `proposed`, `accepted`, `rejected`, `superseded` |
| `principle` | Durable conventions; reviewed before they count | `proposed`, `accepted`, `rejected`, `superseded` |
| `kind` | A record kind definition: typed fields, statuses and policy | `proposed`, `accepted`, `retired`, `rejected` |

The kinds fall into four groups. Behaviour and memory are durable and count
only once the reviewer accepts them; work is temporary and agents write it
freely; structure organises the rest.

| Group | Kinds | What it holds | Reviewed | How it reaches a session |
| --- | --- | --- | --- | --- |
| Behaviour | `principle` | How agents should act | Yes | Loaded into every session as standing instructions |
| Memory | `knowledge` | Facts and past decisions | Yes | Found with `herma recall`; titles are listed in a bound checkout's session index |
| Work | `task`, `note`, `feedback` | What is happening now: the state of an effort, a handoff, an open problem | No | Open tasks are listed in the session index; all three appear in `herma context` |
| Structure | `project`, `kind` | Where records belong and which record shapes exist | `kind` only | Not delivered as content |

Records have stable IDs, text bodies, optional project membership, priority
from 0 to 5 (5 is highest), tags, links to other records, and source references.
Self-links are rejected. Links to archived records remain valid because those
records and their histories are still readable. The server records the
authenticated creator/editor, UTC timestamps and version. Every change stores a
complete revision in the same transaction.

## Who wrote a change

One identity often serves many sessions, and the model behind it can change
from one session to the next. A client may say which session and model wrote:
herma sends `HERMA_SESSION` and `HERMA_MODEL` as the `Herma-Session` and
`Herma-Model` headers, and the server keeps them on the revision, where
`herma history` and `herma watch` show them as `session` and `model`, and
`herma review` prints them under each proposal for the version it shows. The
Claude plugin sets both for every command a session runs, with the main loop's
model at the latest prompt, so a subagent's write names its parent's model.
Other clients send nothing unless the variables are set. The values are the
client's word, not checked by the server and never used to decide what an
identity may do.

## Roles

Each identity in `credentials.json` has a role:

| Role | Can do |
| --- | --- |
| `reviewer` | Everything, including accepting, rejecting and superseding knowledge and principles. Reviewer tokens work only on the local Unix socket. |
| `agent` | Read; write tasks, notes, feedback, projects and records of accepted custom kinds; propose knowledge, principles and kinds and edit them while proposed. |
| `read-only` | Read, search, context and history. No writes. |

## Review in detail

Agents create knowledge and principles as `proposed`. Proposed records are found
by `list` and search, but never loaded into session context. To approve one, the
reviewer reads it and accepts it:

```sh
herma review
herma --identity owner accept RECORD_ID@VERSION [RECORD_ID@VERSION ...]
herma --identity owner accept NEW_ID@VERSION --replaces OLD_ID
herma --identity owner reject RECORD_ID [RECORD_ID ...] [--reason TEXT]
```

`herma review` prints each proposal for reading: its ID and version
(`rec_…@3`), project (by name, or `global`), author and date, then the title,
the full body and the sources, grouped under Principles, Knowledge, Kinds and
Pending kind changes. When the client that wrote the version shown
[said which session and model it was](#who-wrote-a-change), a last line names
them (`session: … · model: …`), so you can go back to the conversation the
proposal came from. A line counts what `--limit` left out, and the last line
is the `accept` command for the proposals shown, at the versions shown. Any
identity can run it; `--format json` prints the raw lists instead.

After the queue, review lists up to ten accepted records that were neither used
nor changed in the last 30 days, least used first, in the columns of
[`herma usage`](api.md#usage-counts), with a count of the rest. They are not
proposals and nothing happens to them unless you reject one. `--idle-days N`
(1-3650) changes the span and `--idle-days 0` leaves the list out; in JSON it is
the `unused` key. Principles are never listed, and a server too old to answer
leaves the list out. `review -i` does not show it.

Record text is written by agents, so the text output of `review`, `get`,
`list` and `context` shows control characters as escapes such as `\x1b` or `\n` instead of
sending them to the terminal.

On the server, the reviewer can go through the same queue and decide as they read:

```sh
herma --identity owner review -i
```

It shows one item at a time and asks `[a]ccept [r]eject [s]kip [q]uit`. Rejecting
a proposal asks for a one-line reason; rejecting a pending kind change discards
it. Each decision applies to the version that was shown, so an item an agent
edited meanwhile is reported under Failed and left as it is. Quitting, or the end
of input, keeps the decisions already made. A summary of what was accepted,
rejected, skipped and failed ends the run, which exits nonzero if any failed.

`accept` takes each record as `ID@VERSION`, the version you read, and refuses a
bare ID: a proposal an agent edited after you read it is reported under `failed`
and stays proposed. It reports every record under `accepted`, `superseded` or
`failed`; one failure does not stop the others, but the command exits nonzero.
`--replaces` marks the old record `superseded` only after the new one is
accepted, so one of them always applies. Pending kind changes need
`update KIND_ID --version N --accept-pending`.

Before accepting, `accept` and `review -i` look for an accepted record of the
same kind whose title says nearly the same thing (most of the words in common).
`accept` reports such a proposal under `failed` and names the record it
duplicates; accept it with `--replaces` to supersede that record, or reject it.
`review -i` shows the duplicate and asks whether to supersede it. `update
--status accepted` skips the check.

`reject` works the same way for rejecting, and takes proposed records as well as
accepted ones that should stop counting. One `--reason` applies to every record
named:

```sh
herma --identity owner reject RECORD_ID [RECORD_ID ...] --reason 'Too specific to one repository'
```

Any other status change uses `update` with `--version`, and a rejection can
carry its reason there too:

```sh
herma --identity owner update RECORD_ID --version N --status rejected --reason 'Too specific to one repository'
```

The reason is one line of 1-300 characters, only a reviewer gives it, and only in
the update that rejects a principle, knowledge record, kind or record of a
reviewed custom kind. The record shows it as `review_reason` until it leaves
`rejected`.

Kind definitions follow `proposed`, `accepted`, `retired` or `rejected`, and only
the reviewer moves them (see Custom kinds). `herma review` lists proposed kinds under Kinds and
accepted kinds with a pending change under Pending kind changes (`kinds` and
`pending_kind_changes` in `--format json`).

Accepting requires at least one `--sources` entry. The server records
`reviewed_by` and `reviewed_at`. Agents cannot change accepted, rejected or
superseded records; to improve one, create a new proposed record that links to
it, and the reviewer accepts it with `--replaces`.

## Custom kinds

Beyond the six built-in coordination and memory kinds and the built-in kind
`kind`, an agent can propose a new kind and you accept it.
A kind is a definition file in JSON. This one describes a bookmark log:

```json
{
  "schema": {
    "url":      {"type": "url", "required": true, "unique": true},
    "platform": {"type": "enum", "values": ["web", "x", "youtube", "arxiv"]},
    "read_at":  {"type": "date"},
    "rating":   {"type": "integer", "min": 1, "max": 5},
    "authors":  {"type": "string-list"}
  },
  "statuses": ["unread", "reading", "done"],
  "policy": {"review": false, "writers": "agent", "recall": true}
}
```

Field types:

| Type | Value |
| --- | --- |
| `string` | One line, 1-300 characters |
| `text` | Up to 16 KiB |
| `integer`, `number` | Optional `min` and `max` |
| `boolean` | `true` or `false` |
| `date` | `YYYY-MM-DD` |
| `datetime` | RFC 3339, stored in UTC |
| `url` | Absolute `http` or `https` URL, up to 2,048 bytes |
| `enum` | One of `values` (1-100 names) |
| `string-list` | Up to 50 distinct strings, each 1-300 characters |

Any field may set `required: true`. A `string`, `url`, `integer`, `date` or
`datetime` field may set `unique: true`. A schema has at most 30 fields and the
definition is at most 16 KiB.

Policy keys:

| Key | Meaning |
| --- | --- |
| `review` | `true` gives records the `proposed`, `accepted`, `rejected`, `superseded` lifecycle, judged only by the reviewer, and the definition must not list `statuses`. `false` requires `statuses` (1-20 names); the first is the default. |
| `writers` | `agent` or `reviewer`: the lowest role that may create and update records. |
| `recall` | Whether `herma recall` searches the kind. |
| `context` | Optional `{"statuses": [...], "order": "priority"\|"recent", "max_records": N}` (1-20) to list records in session context. |

### Lifecycle

```sh
# Agent: propose the kind. NAME matches ^[a-z][a-z0-9_]{0,39}$; built-in names
# and the reserved name custom are refused.
herma kind propose bookmark --file def.json --body 'Links worth reading later.'

# Reviewer: see it under "kinds" in the queue, then accept it.
herma --identity owner review
herma --identity owner update KIND_ID --version N --status accepted

# Agent: propose a change to the accepted kind (a full replacement document).
herma kind change KIND_ID --file def2.json

# Reviewer: "pending_kind_changes" in the queue lists these. Apply one.
herma --identity owner update KIND_ID --version N --accept-pending

# Reviewer: stop new records; existing ones stay readable and editable.
herma --identity owner update KIND_ID --version N --status retired

# Reviewer: turn down a proposed kind. This is final and frees the name.
herma --identity owner update KIND_ID --version N --status rejected
```

`herma kind list` shows the kinds. A kind is `proposed`, `accepted`, `retired` or
`rejected`; you can move a retired kind back to `accepted`. A rejected kind stays
listed but holds no claim on its name, so a new kind can be proposed under it, and
no records can be written for it. A rejected kind cannot be changed. Only a proposed kind can be
archived. The name and project never change. A kind may be tied to a project
with `--project ID`, and then its records must belong to that project; otherwise
it is global. No records can be written until the kind is accepted.

On an accepted kind, agents change only `fields.pending`. `--accept-pending`
applies it in one transaction. Adding optional fields, enum values or statuses,
loosening limits, or changing `recall`, `context` or `writers` is accepted
directly. For any other change, the server checks every live record of the kind
against the new definition and refuses, naming up to five, if any would break.
A change of `review` is refused while any record of the kind exists, archived
ones included.

### Writing records

```sh
herma create --kind bookmark --title 'Raft paper' \
  --field url=https://raft.github.io/raft.pdf --field rating=5 \
  --field authors='Ongaro,Ousterhout'
herma update RECORD_ID --version 2 --field rating=4 --field read_at=
```

`--field name=value` is repeatable. On update, `name=` removes the field; on
create it is refused. `--fields-file path.json` takes a JSON object instead and
cannot be combined with `--field`. On the command line, `integer`, `number` and
`boolean` fields accept their string forms, and a `string-list` accepts one
comma-separated string; a plain `string` keeps its commas. Through the API,
`fields` is a JSON object, and on update it is a patch: a value sets a field,
`null` removes it and absent keys stay as they are.

A `unique` field refuses a second unarchived record with the same value:

```json
{"error":{"code":"duplicate","message":"fields.url: already used by rec_…","field":"url","existing_id":"rec_…"}}
```

This is HTTP 409. Archived records do not count, and restoring one is checked
like a create. Values are compared exactly, with no URL canonicalization, so
`https://a.com` and `https://a.com/` differ.

Session context ends its header with a line naming the accepted custom kinds
usable in the project, so agents reuse a kind instead of proposing another.
`herma schema` describes each kind's fields.

Context and recall previews show a record's fields, one `name: value` line each
in text context. When they do not fit the budget, they are left out whole and
`fields` is listed in the record's `truncated_fields`.
