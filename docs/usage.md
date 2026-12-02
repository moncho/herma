# Using herma

## Records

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

One identity often serves many sessions, and the model behind it can change
from one session to the next. A client may say which session and model wrote:
herma sends `HERMA_SESSION` and `HERMA_MODEL` as the `Herma-Session` and
`Herma-Model` headers, and the server keeps them on the revision, where
`herma history` and `herma watch` show them as `session` and `model`. The
Claude plugin sets both for every command a session runs, with the main loop's
model at the latest prompt, so a subagent's write names its parent's model.
Other clients send nothing unless the variables are set. The values are the
client's word, not checked by the server and never used to decide what an
identity may do.

## Roles and review

Each identity in `credentials.json` has a role:

| Role | Can do |
| --- | --- |
| `reviewer` | Everything, including accepting, rejecting and superseding knowledge and principles. Reviewer tokens work only on the local Unix socket. |
| `agent` | Read; write tasks, notes, feedback, projects and records of accepted custom kinds; propose knowledge, principles and kinds and edit them while proposed. |
| `read-only` | Read, search, context and history. No writes. |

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
Pending kind changes. A line counts what `--limit` left out, and the last line
is the `accept` command for the proposals shown, at the versions shown. Any
identity can run it; `--format json` prints the raw lists instead.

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

Manage identities with `herma identity add NAME [--role agent|read-only|reviewer]`
and `herma identity revoke NAME`. A running server applies changes within about two
seconds, or immediately on `SIGHUP`. The server always keeps at least one
reviewer: it rejects a change that would leave none and keeps the previous
identities.

The CLI sends reviewer commands over the socket next to the credentials file
(override with `--socket` or `HERMA_SOCKET`) and everything else over TCP.
`herma whoami` shows the identity, role and listener in use. The default identity is
`local-agent`, so commands run without `--identity` can never approve anything.
`herma hook install` and `herma hook session-start` refuse reviewer identities.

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

## Working through the CLI

```sh
# Save the returned project ID for subsequent commands.
herma create --kind project --title 'Repository sessions' --status active

# Replace PROJECT_ID with that ID.
herma --identity session-a create --kind task \
  --project PROJECT_ID --title 'Session A is editing the API' --priority 4 \
  --body 'Working in internal/api; please coordinate overlapping edits here.' \
  --status in_progress --owner session-a --sources ISSUE_URL \
  --request-id api-session-a-start-1

# A fresh session receives a bounded context packet.
herma --identity session-b context --project PROJECT_ID

# Leave a handoff; use returned coordination IDs in --links.
herma --identity session-a create --kind note \
  --project PROJECT_ID --title 'API handoff' --tags handoff \
  --body 'Changed request validation. Race tests pass. Next: review the retry path.' \
  --links COORDINATION_ID --sources ISSUE_URL,COMMIT_URL

herma history COORDINATION_ID
herma list --project PROJECT_ID --kind task --status open
herma list --project PROJECT_ID --kind note --tag handoff
```

Inside a checkout with a `.herma-project.json`, `create` puts tasks, feedback,
notes and custom-kind records in the bound project when you omit `--project`;
pass `--project ''` to leave one without a project. Knowledge and principles stay
global unless you pass `--project`.

Global flags (`--url`, `--credentials`, `--identity`, `--socket`) go **before**
the command. Record/filter flags go after it; for updates, flags go after the
record ID. Use `--body-file notes.md` for multiline text, and comma-separated
`--tags`, `--terms`, `--links` and `--sources`. An explicitly empty update flag clears that
field. The API accepts arrays directly when a value itself contains a comma.

Commands return JSON to standard output and errors to standard error with a
nonzero exit code. `herma help` lists all commands, and `herma schema` describes the
live API, record fields, filters and limits. Its `kinds` are grouped as
`builtin`, `accepted`, `proposed`, `retired` and `rejected`; each entry lists the kind's
name, statuses, default status, fields and policy, and custom kinds add their
definition `record_id`, `description`, `pending` change and `project_id`.

### Conflicts, retries and archival

An update must include the version you read. A stale update returns HTTP 409
without changing the record. Fetch the current record, reconcile your changes,
then submit the new version. Do not blindly overwrite another session's work.

Use the **same** `--request-id` to retry an uncertain write with identical input.
The server returns the original result without duplicating it, even after a
restart. Reusing that key with different input returns 409. Keys are scoped to
the authenticated identity and cover both creates and updates. The CLI generates
a key if none is supplied; use explicit keys in resumable agent workflows.

```sh
herma update RECORD_ID --version 3 --archived true
herma list --include-archived
herma update RECORD_ID --version 4 --archived false
```

Notes allow archival/restoration only. To correct a note, append a new note
linking to the earlier record. Archived records remain readable by ID and in
history and export. There is no hard-delete endpoint.

## Reading records by hand

`list` and `get` print JSON for programs. With `--format text` they print for a
person: `list` gives one line per record with its id, kind, status, last update
and title, then how to see the rest when the page is not the whole result;
`get` gives the record's header, dates, lists and typed fields, then the title
and body.

```sh
herma list --kind knowledge --status accepted --format text
herma get RECORD_ID --format text
```

## MCP endpoint

The server also speaks the Model Context Protocol at `/mcp`, over the
Streamable HTTP transport in its stateless form: each JSON-RPC request is one
POST answered with one JSON response, with no sessions and no server-initiated
stream. The same bearer tokens and roles apply as to the REST API, so an agent
identity can read, propose and coordinate, a read-only identity can only read,
and a reviewer token is refused over TCP as everywhere else.

Four tools carry the memory: `recall` (search reviewed knowledge and
principles), `get` (one record by ID), `principles` (the accepted principles as
markdown, global or for one project) and `propose` (a knowledge or principle
proposal with at least one source and, to make it findable, search terms,
created as `proposed` by the calling identity). Three carry coordination: `context` (one project's open tasks,
recent notes and feedback as text, as `herma context` prints them without the
principles), `create` (a task, note or record of a custom kind; knowledge and
principles are refused, they go through `propose`) and `update` (change a
record by ID, passing the `version` last read; a record that changed since
fails the call). The server's `instructions` tell the model to call
`principles` at the start of a session, `recall` before a decision with
history, and to keep the state of its work in tasks and notes.

Any client that speaks Streamable HTTP with a bearer header can connect. For
Claude Code, with the token of an agent identity (`herma identity add NAME
--client-file PATH` writes one for another machine):

```sh
claude mcp add --transport http herma https://HOST/mcp --header "Authorization: Bearer TOKEN"
```

The endpoint is listed in `herma schema`. Agents that get herma's hooks
(Claude Code and Codex) do not need it; it is for every other agent, and for
hosts where the `herma` binary cannot run next to the agent.

## Session context

`herma context` (or `herma context --project ID`) prints compact text: a header line,
the trust and recall lines, a `Custom kinds: a, b (herma schema for fields)` line
when the project has accepted custom kinds, then accepted principles and a
section for each kind whose policy puts it in context. Built-in sections are
open tasks, unresolved feedback, recent handoff notes and (with
`--include-durable`) accepted knowledge. Custom kinds follow by name, each
capped by its `max_records`. Empty sections are left out, and a custom kind's
section appears only when at least one of its records fits the budget. A
closing line lists omitted and clipped records; `custom N` counts records of
custom kinds whose sections are not listed. `--principles omit` leaves
principles out.

`--format json` prints the API's packet. Besides `project`, `scope` and
`recall`, it has `kinds` (at most 20 names) with `kinds_more` for the rest,
`principles` with `principles_omitted`, `sections` as a list of
`{kind, heading, records, total, omitted}`, and `custom_omitted`.

The whole response is capped at **10,000 bytes by default** in either format.
Use `--max-bytes N` (2–64 KiB), or set `max_bytes` in the project binding.
Principles come first and may use at most half of the budget; coordination gets
whatever they leave. Each record preview uses at most 2 KiB or a quarter of the
budget, whichever is smaller.

The session hook does not load these records' bodies. It loads principles
(see [Principles](#principles)) and, in a bound checkout, an index from
`GET /v1/context?project_id=ID&format=index`: plain text with the titles and IDs
of open tasks and accepted knowledge, newest first, and counts of the other
sections. It is empty when nothing applies and at most 4,000 bytes; a closing
`Not shown:` line counts what did not fit.

```text
herma index · My repository · read one with mcp__herma__get or: herma get ID
Open work (unreviewed, kept by agents):
- rec_… · in_progress · 2026-10-14 · Events API v2
Knowledge (reviewed):
- rec_… · Spanner FORMAT_TIMESTAMP defaults to America/Los_Angeles
Also in herma: Notes 3 (latest 2026-10-09) — read them with: herma context
```

A session opens a record with `herma get ID`, and reads the full packet with
`herma context` when it judges it matters. Against an older server the hook
falls back to `format=summary`, which returns one line of counts such as

```text
herma coordination: Feedback 1 · Tasks 2 · Notes 3 (latest 2026-10-09) — read them with: herma context
```

Each part is a section heading and its record count, in context order. A trailing `+` means more
records exist than the count shows, and a section of recent items adds the date
of its latest record. The `principles` parameter of `GET /v1/context` accepts
`include` or `omit` only.

To stop using herma in a checkout, delete `.herma-project.json` and
`.claude/rules/herma/`; an archived project's rules file is removed at the next
session start.

Other projects, archived records and accepted knowledge are excluded by
default. `context --include-durable` adds accepted knowledge after the
principles; proposed, rejected and superseded records never enter context and are
available through `get`, `list`, search and export. The session hook does not
include knowledge: `herma recall` finds it.

## Principles

Accepted principles are how sessions learn how you want agents to work. Global
principles apply everywhere; a project's principles apply in its bound checkouts.

`herma principles` prints the global accepted principles as markdown, and
`herma principles --project ID` prints only that project's. The API serves the
same text at `GET /v1/principles` and `GET /v1/principles?project_id=ID`; both
are empty when no principles apply. Tools
without a hook can fetch them this way.

The session hook keeps them in each client's standing instructions:

- **Claude Code:** global principles in `~/.claude/rules/herma/global-principles.md`,
  and a bound checkout's in `<checkout>/.claude/rules/herma/principles.md` (next to
  a `.gitignore` containing `*`). Claude loads both as rules on every start,
  resume and compaction without using hook space. Hook context repeats a set once
  when it changed after the session loaded the file, and Claude's 10,000-character
  hook cap is never exceeded. If a binding is in your home directory, its
  principles arrive in hook context instead of a rules file. A file is written
  only when `~/.claude` exists.
- **Codex:** global principles in a block of `AGENTS.md` in the Codex home
  (`$CODEX_HOME`, else `~/.codex`), written only when that folder exists. A bound
  checkout's principles come inline in the hook context.

The block is delimited by these two lines:

```text
<!-- herma:principles:start — generated; edit principles in herma -->
<!-- herma:principles:end -->
```

herma rewrites only what is between them, and text outside the markers is never
changed. If the markers are unpaired or repeated, herma leaves the file alone and
warns in sessions started in a bound checkout; fix the file by hand. Sessions in
unbound folders stay silent and leave the old block as it is. Do not edit generated files; change principles in
herma and the next session start updates them.

## Recall

`herma recall "words"` searches accepted knowledge and principles, and records of
any kind whose policy sets `recall: true`, and returns the best matches first.
Each result carries `"reviewed": true` or `false`, so you can weigh
unreviewed content:

```sh
herma recall "snapshot pruning"
herma recall "retry backoff" --include-proposed --limit 5
```

A record matches when it contains any of the words; longer words also match
their stem, so `retries` finds `retry`. Title matches count more than body
matches, and the checkout's project comes before global records.

Recall matches words, not meaning, so a query phrased differently from a
record misses it. A record's search terms close that gap: up to 16 other words
or short phrases someone might look it up by, given with `--terms` when
proposing and matched like its body without being part of its text:

```sh
herma create --kind principle --title 'Keep dates and ETAs out of status updates' \
  --body-file principle.md --sources 'session:2026-10-09' \
  --terms 'deadline,estimate,timeline,progress report,schedule'
```

Write six to ten: synonyms, the situation the record applies to, the mistake
it prevents, and leave out words already in the title. `herma review` shows
them with the proposal. Like the rest of an accepted record, only the reviewer
changes them: `herma update ID --version N --terms 'a,b'`.
 Without
`--project`, recall uses the nearest `.herma-project.json`, or searches every
project when there is none. `--include-proposed` adds unreviewed records,
marked by `"status": "proposed"`.

The compact JSON response fits `--max-bytes` (default 8 KiB, 2–64 KiB). Long
bodies are cut and marked with `body_truncated`; `omitted` counts matches that
did not fit. Use `herma get ID` for the complete record. Search does not segment
Chinese or Japanese text into words.

## Usage

`herma usage` shows how often agents were given each record recall can return,
least used first, so you can see which accepted records are used and which
never come up:

```text
RECALLED  FETCHED  LAST USED   ACCEPTED    ID                                    KIND       TITLE
       0        0  never       2026-10-15  rec_8634111fdd75d3d94817dec81c9533de  knowledge  Snapshots are pruned by count
       2        1  2026-11-20  2026-10-09  rec_86436fbf4fdc3956b931d8447da6fbb4  knowledge  SQLite runs in WAL mode
```

`RECALLED` counts recall responses that included the record; a match left out
because the response was full is not counted. `FETCHED` counts reads of the
record by ID (`herma get`, the MCP `get` tool). Reads by the reviewer are not
counted, since the reviewer reads every record while judging it. Counting never
changes a record: its version, history and `updated_at` stay as they were.

Session start is not counted either. Principles reach every session through the
instruction files whether or not they apply, so a principle's counts say only
how often it was searched for or opened, not how often it was followed. The
counts are most telling for knowledge, which agents see only when they ask.

Counting starts when the server is upgraded to a version with this command, so
compare a record's counts with its `ACCEPTED` day before judging it unused.
Without `--project`, usage lists the bound project's records and global ones, or
every project when the checkout has no binding. `--limit` (default 100, at most
200) caps the list and `--format json` prints the API response.

## Watching changes

`herma watch` prints every record change as it is committed, one JSON object
per line, until you interrupt it:

```sh
herma watch --kind task
```

```json
{"seq":3,"action":"created","actor":"local-agent","at":"2026-11-22T21:42:34Z","record":{"id":"rec_23000c2a9baf54f6911bef667ed211a6","kind":"task","title":"Draft the release notes","status":"open","archived":false,"version":1}}
{"seq":4,"action":"updated","actor":"local-agent","at":"2026-11-22T21:42:35Z","record":{"id":"rec_23000c2a9baf54f6911bef667ed211a6","kind":"task","title":"Draft the release notes","status":"done","archived":false,"version":2}}
```

herma only reports. It runs nothing when a record changes; whatever reads the
lines decides what to do, for example tell you when a task becomes blocked:

```sh
herma watch --kind task | while read -r change; do
  [ "$(printf '%s' "$change" | jq -r .record.status)" = blocked ] || continue
  my-notifier "herma: blocked: $(printf '%s' "$change" | jq -r .record.title)"
done
```

Keep readers to telling a person. Tasks, notes and feedback are written by
any agent identity and nobody reviews them, so a reader that started an agent
from one would let whoever holds an agent token direct work on your machine.
Act on a record's text only when the reviewer accepted that record; see the
[design notes](design.md).

Each line shows the record as that write left it, without its body, and the
writer's `session` and `model` when its client reported them; read the
rest with `herma get`. `seq` numbers writes in commit order across all records.
Without `--after`, watch starts from now; `--after N` continues after change N,
so a reader that remembers the last `seq` it handled misses nothing across
restarts, and `--after 0` replays the whole history. `--kind` keeps one kind.
Without `--project`, watch follows the bound project's records, or every
project when the checkout has no binding. Unlike recall, a project's feed
leaves out global records, so a global record is not reported once per project.

Watch keeps going while the server is unreachable or failing, retrying after
1 second and then up to every 30, and says so on stderr. It exits with an
error when the server refuses the request, since asking again would not help.

Underneath is `GET /v1/changes?after=N`, which returns the changes after a
cursor and `next`, the cursor to continue from. `wait=S` (up to 25 seconds)
holds the request until a matching write commits, which is how watch learns of
a change at once without the server calling anyone. Every role may read it.
After a restore from an older backup the numbers start again from that
backup's last change: a cursor ahead of it is moved back to it, and a reader
may see numbers it has seen before.

## Search and lists

Search uses SQLite FTS5 over title, body, search terms and the textual fields of
custom kinds (`string`, `text`, `url` and `string-list`). Query words are treated as plain text
and all must match. Matching is by tokenizer terms, not arbitrary substrings:
Chinese or Japanese text without separators can be indexed as a whole run, so
searching for an embedded word may miss it. Language-aware segmentation is not
implemented yet. Filters are combined with AND. Lists default to 50 records
and support up to 200 per page with `--limit` and `--offset`.

### Filtering and sorting

On a list with `--kind`, `--where` filters by a typed field and `--sort` orders
the result. `--where` can repeat; filters combine with AND and with the other
filters.

```sh
herma list --kind bookmark --where 'rating>=4' --sort -read_at
herma list --kind bookmark --where 'platform=youtube' --where 'read_at missing'
herma list --kind bookmark --where 'authors has Hipp' --sort title
```

Quote each expression for the shell. A filter is `<field><op><value>`,
`<field> has <item>`, `<field> exists` or `<field> missing`. The field name
ends at the first operator and the rest, trimmed, is the value, so values may
contain spaces and operator characters.

| Operator | Field types | Meaning |
| --- | --- | --- |
| `=`, `!=` | string, text, integer, number, boolean, date, datetime, url, enum | equal, not equal |
| `<`, `<=`, `>`, `>=` | integer, number, date, datetime, string, url | numbers compare numerically, dates by calendar day, datetimes by instant to the millisecond, strings and urls by bytes |
| `has` | string-list | the list contains this exact item |
| `exists`, `missing` | every type | the field is set, or not |

Values follow the field's write rules, so `rating>=four` on an integer field is
an error, as is an unknown field or an operator the field's type does not
accept. Because the value is trimmed, a text value with leading or trailing
spaces can't be matched exactly. `has` matches one whole list item:
`tags has a,b` looks for the item `a,b`, not for `a` and `b`. `!=` also matches
records without the field. You can give at most 10 filters.

`--sort` takes up to 3 comma-separated keys, such as `--sort -read_at,title`.
A leading `-` sorts descending. Records without a value come last, and ties
break by record ID. Keys are a scalar field of the kind, or one of `priority`,
`created_at`, `updated_at`, `title` and `status`; the core keys win over a field of
the same name. Without `--sort`, lists keep the default order: priority, then
most recent update.

Field filters and field sort keys need `--kind`; only the core sort keys work
without it. Through the API the same query is
`GET /v1/records?kind=bookmark&where=rating%3E%3D4&sort=-read_at`. URL-encode
`where`, because a raw `+` in a UTC offset such as `+02:00` decodes to a
space. Repeat `where` for more filters.

See [the agent workflow](agent-workflow.md) for a session handover pattern.
