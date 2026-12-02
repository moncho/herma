# The command line

Every command, its flags and its output. `herma help` and `COMMAND --help` list the same options.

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

Commands print JSON to standard output, except `context`, `review`, `usage` and
`principles`, which print text (as `list` and `get` do with `--format text`).
Errors go to standard error with a nonzero exit code. `herma help` lists all commands, and `herma schema` describes the
live API, record fields, filters and limits. Its `kinds` are grouped as
`builtin`, `accepted`, `proposed`, `retired` and `rejected`; each entry lists the kind's
name, statuses, default status, fields and policy, and custom kinds add their
definition `record_id`, `description`, `pending` change and `project_id`.

## Conflicts, retries and archival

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

## Search and lists

Search uses SQLite FTS5 over title, body, search terms and the textual fields of
custom kinds (`string`, `text`, `url` and `string-list`). Query words are treated as plain text
and all must match. Matching is by tokenizer terms, not arbitrary substrings:
Chinese or Japanese text without separators can be indexed as a whole run, so
searching for an embedded word may miss it. Filters are combined with AND. Lists default to 50 records
and support up to 200 per page with `--limit` and `--offset`.

## Filtering and sorting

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
`authors has a,b` looks for the item `a,b`, not for `a` and `b`. Only fields
of the kind's schema can be filtered; built-in lists such as `tags` cannot. `!=` also matches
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
