# Recall, usage, changes and MCP

The read paths beyond the session hook: search, usage counts, the change feed and the MCP endpoint.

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
matches. Among equally relevant matches, the checkout's project comes before
global records.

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

## Usage counts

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
`--idle-days N` (1-3650) keeps only the accepted records that were neither
used nor changed in the last N days: no recall, no read by ID and no write since
then. It leaves out principles, whose counts say little, and records of kinds
that are not reviewed. `herma review` ends with this list for 30 days. A record
untouched since before counting started looks idle from the day of the upgrade,
whatever its use before.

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
[design notes](../design.md).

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
