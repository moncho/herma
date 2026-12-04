# Design notes

```text
SessionStart hook / agent CLI / HTTP client
          │ authenticated JSON over HTTP(S)
          ▼
one Go service process
          │ transactions, revision checks, replay keys
          ▼
SQLite on local disk
  records + FTS5 index + immutable revisions + idempotency receipts
```

`cmd/herma` supplies process cancellation and exit status. `internal/cli` manages
commands, local credentials and server startup. `internal/client` supplies a
bounded HTTP transport that refuses redirects. `internal/api` handles auth,
strict input parsing, context assembly and export. `internal/store` owns
validation, references, search and all transactional writes.
`internal/project` resolves a repository's nonsecret binding; `internal/hooks`
merges client hook configurations while preserving other settings.
`internal/safetext` shows control characters in record text as escapes; the CLI's
text output and the server's text context both print record text through it.

The product scope is memory that shapes agent behavior: principles first,
reviewed knowledge second. Agents propose principle and knowledge records and the
reviewer accepts them; the issue tracker owns real tasks. herma also holds
coordination records that agents may use freely: task records hold the state
of long-running work and session working intent, ownership and blockers with
source links, and notes describe handoffs. Session start loads reviewed
principles as standing instructions and, in bound checkouts, an index of the
titles of open tasks and accepted knowledge; bodies are pulled with `herma get`,
`herma context` or `herma recall` when an agent judges they help.

Only reviewed principles are meant to shape behavior, and agents copy what they
see in context, so unreviewed records are never delivered as standing
instructions.

The same line holds for whatever reads the change feed. A reader may tell a
person about a change to a record of any kind. It may act on a record's text,
for example by starting an agent with it, only when the reviewer accepted that
record. Tasks, notes and feedback are written by any agent identity and never
reviewed, so a reader that ran them would let whoever holds an agent token
direct work on the reader's machine. herma cannot enforce this, because
readers run outside it; it is the rule to build them by.

Principles travel in instruction files (Claude user and project rules, a managed
block in Codex's AGENTS.md) rather than in hook context. Hook context is capped
(Claude: 10,000 characters) and cannot guarantee the full set arrives.

## Data and concurrency

Each record has indexed metadata and a full JSON snapshot. Every successful
write updates the record, search index, revision and optional idempotency receipt
in one SQLite transaction. The expected version is checked inside that
transaction. The database uses WAL, foreign keys and a busy timeout; one database
connection serializes this first version's work.

The API holds a read lock only while building context and export snapshots, and
an exclusive lock only around committed create/update operations. It reads and
validates request bodies before locking and encodes/writes responses after
unlocking. Slow uploads or downloads therefore cannot hold that lock. This
guarantee assumes one service process owns the file. Source references are intentionally distinct from the
authenticated identity and cannot override authorship. So are the session and
model a client reports: revisions keep them beside the actor as unverified
provenance, so mistakes can be traced to one session or model, and nothing
authorizes on them.

Search rows are keyed by an FTS rowid stored on each record, so writes update
one index row directly.

Versioned edits prevent lost updates. They are not task leases, distributed
locks, or guarantees about what an agent does outside the service.

## Roles and review

Permissions are split by what each check needs. The API refuses every write from
a read-only token before reading the body, and refuses reviewer tokens unless the
request arrived on the Unix socket. The store receives the author's name and role
and enforces the durable-record rules inside the write transaction, next to the
version check (kind definitions, field validation and uniqueness are checked in
that same transaction): agents create knowledge and principles only as proposed and cannot
change them once judged, and accepting requires a source. A reviewer's judgement
sets `reviewed_by` and `reviewed_at`. Kind records follow proposed, accepted,
retired or rejected, and only a reviewer moves them; a rejected kind frees its name.

`herma serve` runs one handler on two listeners: loopback TCP for everyone and a
private Unix socket that marks its requests. Credentials reload on `SIGHUP` or
when the file changes; an invalid file keeps the previous identities.

## Deliberate first-version limits

- Record kinds are definitions: six built-in coordination and memory kinds and the built-in kind `kind` compiled into herma, plus kinds agents propose and the reviewer accepts. Fields are flat and typed; changes to an accepted kind are additive unless no live record breaks; there is no data migration for renamed or retyped fields.
- One reviewer; roles separate the reviewer from agents and read-only sessions.
- Plain-text full-text search and structured filters; no embeddings or model
  calls are required. Recall ranks accepted knowledge with FTS5 `bm25`, any-word
  matching and four-rune stems. A trigram index for substrings and Chinese or
  Japanese segmentation is deferred.
- Field filters and sorts are evaluated over the record's JSON with
  `json_extract`; indexes cover the kind and kind names, not individual fields,
  so a query scans one kind's rows.
- One user-level SessionStart hook per client runs in every folder in Claude Code
  and Codex. It syncs principles to the instruction files, adds the index of open
  work and knowledge in bound checkouts, refreshes at session boundaries, and fails open
  after a short deadline. It does not write a handoff automatically or watch
  other sessions. The Claude plugin looks at them only before a commit: it
  pulls the project's task changes since its last look and holds the commit
  once if other sessions changed open tasks, so the server keeps no session
  state.
- No automatic ingestion, orchestration, issue-tracker synchronization, job
  scheduling or web interface. Agents record coordination changes explicitly.
  The change feed reports writes to whoever asks and runs nothing: a reader
  pulls changes after a cursor, optionally waiting up to 25 seconds, so the
  server never calls out, keeps no subscriptions and holds no reader state.
  Waiting readers are woken in-process, which assumes the one service process
  that owns the file.
- Usage counts are two totals and a last-used time per record, written when an
  agent's recall response includes the record or an agent reads it by ID. They
  do not say which identity or query used it, and a count that fails to write
  is logged rather than failing the read. Review lists accepted records the
  counts show as idle and decides nothing: unused is not wrong, so only the
  reviewer retires one.
- No hard deletion or retention policy; history and retry receipts accumulate.
  Receipts reference the revision they returned rather than copying the record.
- Durability comes from `VACUUM INTO` snapshots that `herma serve` writes into a
  synced folder on an interval; `herma restore` installs the newest valid one.
  Snapshots exclude credentials. JSON export has no import counterpart.
- List offset pagination can shift between separate calls as records change.
  Context and export are consistent within one request.
- Context is capped by the exact bytes of the response in its format (compact
  text or JSON), including metadata and newline: 10 KiB by default,
  configurable between 2 and 64 KiB, so Claude Code's 10,000-character hook
  limit holds. A separate
  100-record candidate limit per category bounds query work. Summaries mark
  clipped bodies/fields and count omitted records. This is not a token estimate.
- Exports are still assembled in memory, with a separate history query per
  record. Preparation has a 20-second budget, and the API rejects exports above
  16 MiB before committing a success response. Exact Content-Length lets clients
  detect interrupted transfers, but slow downloads can still hit the server's
  write timeout. Large archives will need streaming export and retention work.

SQLite's WAL mode allows concurrent readers but only one writer at a time; the
database does not eliminate application-level edit conflicts. See
[SQLite's concurrency documentation](https://sqlite.org/wal.html#concurrency).

## Trying the API and the example

```sh
herma identity add session-a
herma identity add session-b
herma schema
herma list
go run -buildvcs=false ./examples/handover
```

The example creates a demo project, handoff and coordination record as
`session-a`, retrieves them as `session-b`, completes the coordination record at
its expected version, and leaves a handover note. It prints the record IDs and
authenticated revision authors. Each run creates a new demo project. Restart
persistence and competing edits are also exercised by the integration tests.
