# The server

Everything about running the herma server: installing, the data folder, identities, remote clients, errors, export and backups. For the common path, see the [guides](../README.md#guides).

## Installing

Requires **Go 1.27 or later**. The SQLite driver is pure Go; no C compiler,
separate database server, model API key, or hosted account is required.

Install herma from a checkout, then initialize and start it:

```sh
make install          # copies bin/herma to /usr/local/bin; BINDIR=~/.local/bin picks another folder
herma init
herma serve
```

Where `/usr/local/bin` belongs to root, as on most Macs, run `sudo make install`.

`go install github.com/moncho/herma/cmd/herma@latest` works as well, as does a
release archive from GitHub: unpack it and put `herma` on your PATH. `herma
version` shows which build is installed. The binary
carries the Claude Code plugin, so it needs no checkout beside it.

## Upgrading in detail

```sh
herma upgrade --check   # the installed build and the newest release
herma upgrade           # install the newest release over this binary
```

`herma upgrade` downloads the release archive for this machine from GitHub,
checks it against the release's `SHA256SUMS`, runs the new binary once to see
that it reports the release it claims to be, and then replaces the installed
binary in one rename. A failure at any step leaves the installed binary as it
was. It then rewrites the Claude Code plugin in the data folder when one is
installed there. `--version v0.2.0` installs that release instead of the newest.
`herma upgrade --plugin` only rewrites the installed Claude Code plugin from
the running binary, and takes no other option.
It needs no Go toolchain, checkout, server or credentials, but it must be able
to write the folder holding the binary. When that folder needs it, run
`sudo herma upgrade`: the plugin is then written as the owner of the data
folder, not as root, so it stays readable to you. The checksum catches a damaged download;
it comes from the same release as the archive, so it does not prove who built it.

Run it on every machine: clients first, then the server. The hook and the
plugin name the binary by path, so they need no reinstalling. On the server
machine, restart `herma serve` afterwards (with the launch agent:
`launchctl kickstart -k gui/$(id -u)/local.herma`), since the running process
keeps the old build until then. `herma status` reports both sides under
`version`, and the Claude Code status line shows `server vX ≠ vY` while they
differ, so a half-finished upgrade is visible. herma never upgrades itself
unasked.

## Data folder, listeners and signals

herma keeps its data in one folder, `~/.config/herma` unless `HERMA_DIR` names
another. Initialization creates the folder (`0700`) and `credentials.json` in it
with two identities, `owner` (the reviewer) and `local-agent` (an agent), without
overwriting an existing file. New identities are agents unless you pass
`--role`. The database is `knowledge.sqlite3` in the same folder, and the
service listens on `127.0.0.1:8765` and on a private Unix socket, `herma.sock`,
next to the credentials. Because nothing depends on the working folder, client
commands work from any directory. Keep the server terminal running and use
another terminal for client commands. Stop a foreground server with Ctrl-C;
closing its terminal leaves it running, because the server treats `SIGHUP` as a
request to reload credentials.

## Running as a macOS service

Once credentials have been initialized, run the server in the background,
independently of a terminal or chat. Stop any foreground `herma serve` process
first.

```sh
herma service start
herma service status
herma list
```

`herma service start` writes a launch agent,
`~/Library/LaunchAgents/local.herma.plist`, that runs the herma you started it
with on the data folder (`HERMA_DIR` picks another), and loads it. macOS
manages the process, restarts it if it fails and starts it again at every
login, so it survives a reboot once you log in. Logs are in `server.log` in
the data folder. It needs no checkout and no `sudo`. It refuses to start
without credentials (run `herma init` first) and from a temporary `go run`
build. Running it again replaces the agent with exactly the options you give
it, so pass `--backup-dir` again to keep backups. `herma service restart`
restarts the running agent with the options it has, for example after
`herma upgrade`. Credential changes are picked up automatically.

`herma setup` creates the identities when there are none, runs
`herma service start` (with `--backup-dir` when you pass it), installs the
session hook for each of Claude Code and Codex that has a home folder here,
and waits up to ten seconds for the server to answer. It keeps what is
already there, so running it again is safe. Off macOS it skips the service
and says to run `herma serve` yourself.

It starts and hooks nothing on a client machine: when the credentials file
(with `HERMA_REVIEWER_CREDENTIALS`, if set) holds no reviewer, so no server
could run here, it skips the service and the hook and says to use
`herma join`. An installed launch agent is kept as it is, options and backup
folder included; `herma service start` replaces it.

`herma service status` reports whether the agent is `installed` (the file
exists), `loaded` into launchd and `running`, with its `pid`. `herma service
stop` unloads the agent and removes its file. From a checkout, `make
service-start`, `make service-stop` and `make service-status` run the same
commands with the installed herma; `make service-start` takes `BACKUP_DIR=…`
and `REVIEWER_CREDENTIALS=…`.

To take automatic backups, pass a folder that your sync tool copies off the
machine, such as iCloud Drive or Dropbox. It must exist:

```sh
herma service start --backup-dir "$HOME/Library/Mobile Documents/com~apple~CloudDocs/herma-backups"
```

macOS keeps background services out of iCloud Drive until you allow it: add the
installed `herma` to System Settings → Privacy & Security → Full Disk Access, or
the service waits on the folder and logs that it is still waiting. macOS ties
the permission to the binary, so a newly built herma may need it again.

Give each database its own folder. On a new machine, run `herma restore` before
starting the service with a backup folder: herma refuses to serve a database
with fewer revisions than the newest snapshot in the folder.

To keep the reviewer token out of the agents' `credentials.json`, add
`--reviewer-credentials /absolute/path/reviewer.json`; see
[keeping the reviewer token out of the agents' file](#keeping-the-reviewer-token-out-of-the-agents-file).

In the foreground, use `herma serve --backup-dir DIR`. See
[backups and restore](#backups-and-restore). On Linux, run `herma serve` under
your own service manager; `herma service` works only on macOS.

If a client reports `connection refused`, or a reviewer command reports that
nothing is listening on the socket, no service is running for these credentials.
Start it with `herma service start` on macOS, or keep `herma serve` running in
another terminal. The database and credentials remain on disk when the server
stops; do not reinitialize them.

## Identities and credentials

Manage identities with `herma identity add NAME [--role agent|read-only|reviewer]`
and `herma identity revoke NAME`. A running server applies changes within a few
seconds, or immediately on `SIGHUP`. The server always keeps at least one
reviewer: it rejects a change that would leave none and keeps the previous
identities.

A reviewer identity reaches the server over the socket next to the credentials
file (override with `--socket` or `HERMA_SOCKET`); every other identity uses
TCP, whatever the command.
`herma whoami` shows the identity, role and listener in use. The default identity is
`local-agent`, so commands run without `--identity` can never approve anything.
`herma hook install` refuses reviewer identities. `herma hook session-start` run
as one warns, loads nothing and lets the session continue.

Each bearer token maps to one named identity and role. Source references and task
ownership are separate from authenticated authorship. This is one reviewer's
knowledge base shared with their agents, not a multi-user service.

`herma serve` listens only on loopback addresses. To reach it from other machines or
cloud sessions, put a tunnel or proxy in front of the TCP port, for example
Tailscale Serve, and give each client its own agent or read-only identity (see
[remote clients](#remote-clients)). Never copy the server's credentials file. A
tunnel forwards only TCP, and the server refuses reviewer tokens over TCP, so a
reviewer token copied to another machine is useless there.

`HERMA_TOKEN` cannot be combined with `--identity` or a nonempty `HERMA_IDENTITY`;
unset it to use a named identity. Tokens are never included in API responses.

## Keeping the reviewer token out of the agents' file

By default `credentials.json` in the data folder holds every identity, so
anything that can read it, including the session hook, also holds the reviewer
token. To keep that token elsewhere, move reviewer identities into a second
private (0600) file and pass it to the server:

```sh
herma serve --reviewer-credentials ~/.config/herma/reviewer.json ...
```

`HERMA_REVIEWER_CREDENTIALS` sets the same path. The server merges both files and
reloads either one when it changes; a name or token appearing in both is an
error, and the merged set must contain a reviewer. Reviewer commands then name
that file and the server's socket:

```sh
herma --credentials ~/.config/herma/reviewer.json --socket ~/.config/herma/herma.sock --identity owner whoami
```

To move an existing reviewer, copy its entry into the new file, restart the
server with `--reviewer-credentials`, then `herma identity revoke owner` from the
main file. Agents still run as your user and can read the new file if they look
for it, so this keeps the token out of the hook and the repository rather than
out of reach.

If an interrupted identity command leaves a lock behind, the error names the
exact lock file. Confirm no other `herma identity` command is running before
removing that file and retrying.

## What the roles protect against

What this protects against: theft of any token from a remote machine, agents
approving knowledge by accident, and stolen agent or read-only tokens. What it
does not: an agent process running as your own user on the server machine can
read the credentials file or connect to the socket, and with shell access it can
run reviewer commands itself (for example `herma --identity owner update ...`), so
that case is out of scope. Agent-client permission rules reduce accidental access
but cannot reliably stop a process from connecting to the socket.

## Remote clients

A machine that reaches the server through the tunnel gets what the server
machine gets, except reviewing: your principles in each session, the
session index and, in the Claude Code CLI, the plugin's status line and tools. Give each
machine its own identity. The quickest way is an invite:

```sh
# On the server machine: the URL is the address the other machine reaches the server at
herma identity add laptop --invite https://herma.example.ts.net
# On the other machine: paste the invite line on standard input
herma join
```

`identity add --invite URL` adds the identity and prints, as `invite`, one line
starting with `herma-invite:` that holds the URL, the identity and its token. It
refuses a reviewer and cannot be combined with `--client-file`. It prints the
invite only to a terminal and otherwise refuses and creates nothing, so a
program or an agent that captures the output doesn't get the token by
accident. An agent that runs commands in a pseudo-terminal can still read it;
the guard prevents accidents, not deliberate attempts. The invite
works until you revoke the identity; it is not single-use, so send it
privately. `herma join` takes the line as its argument or, without one, from
standard input. It asks the server who the token belongs to and refuses an
invite whose token the server does not know, or knows by another name or as a
reviewer. It then writes the identity to the credentials file: a new private
file (0600, in a 0700 folder) when there is none, otherwise an added entry; the
same entry again changes nothing, and the same name with another token is
refused. Last, it installs the session hook with the invite's URL and identity,
replacing an existing herma hook, for each of Claude Code and Codex that has a
home folder; a read-only identity gets no hook. `HERMA_TOKEN` must be unset.

Or give the machine a client credentials file holding only that identity:

```sh
# On the server machine
herma identity add laptop --client-file ~/laptop-credentials.json
```

The client file is private (0600), is never written over an existing file, and
cannot hold a reviewer. Move it privately to the other machine's data folder as
`~/.config/herma/credentials.json` with the same permissions, and delete the
copy on the server machine. On the other machine, install herma (`make install`
in a checkout, or `go install github.com/moncho/herma/cmd/herma@latest`), then
install the hook once and bind each repository from its root, naming the tunnel URL:

```sh
herma --url https://herma.example.ts.net --identity laptop hook install --client claude
herma --url https://herma.example.ts.net --identity laptop project bind
```

The hook and the plugin record the installed binary's absolute path, and
`herma upgrade` replaces the herma it runs as, so run it as that same binary. To end a
machine's access, run `herma identity revoke laptop` on the server. Sessions
that cannot keep a file, such as cloud sessions, use `HERMA_URL` and
`HERMA_TOKEN` instead; they get session context but not the plugin.

The server can run on any machine with a local disk. To move it, stop the
service, [restore](#backups-and-restore) the newest snapshot into the new
machine's data folder, copy the server's credentials files there privately (snapshots hold no
credentials), start the service and point the tunnel at it. Clients keep their
files.

## One database, one process

The service owns one SQLite database on local disk. Writes and history are
transactional, and context/export hold off API writes while reading a consistent
snapshot. Request-body reads, response encoding and network writes happen
outside that lock, so a stalled client does not freeze other sessions. Run one
service process per database. Do not share the SQLite file over a network
filesystem or open competing service processes against it.

## Internal errors

When a request fails inside the server, the caller gets only
`internal_error` ("the request could not be completed"), or MCP's
`internal error`. The cause is written to the server's stderr, one line each:

```text
2026/11/22 21:04:11 internal error: GET /v1/usage (claude-laptop): SQL logic error: no such table: usage (1)
2026/11/22 21:04:12 internal error: POST /mcp (claude-laptop): tool update: database is locked
2026/11/22 21:04:13 usage count not recorded: GET /v1/recall (claude-laptop): database is locked
```

Each line has the UTC time, the method and path, the identity that asked and
the cause, which is the error's own text. The query string, the request body
and the token are not part of the line. The last form is a usage count that could not be saved; the read it belongs to was
still answered. Requests the caller got wrong (invalid input, a missing
record, a version conflict, a refused role) and requests the caller abandoned
are not logged. `herma serve` in a terminal prints these lines there;
`herma service start` sends them to `server.log` in the data folder.

## Export

```sh
herma export > knowledge-export.json.tmp &&
  mv knowledge-export.json.tmp knowledge-export.json
```

Export includes all records and their revision history, including archived data.
It excludes credentials, idempotency receipts, usage counts and change
numbers; a database backup keeps the counts and the numbers. Treat the export as private.
JSON export is for inspection and portability; there is no JSON import command
yet. The command above replaces the saved export only after a successful
download. The CLI buffers and validates the complete response before writing
stdout, so a truncated transfer fails without printing a partial export.

The server rejects exports larger than 16 MiB with `export_too_large` (HTTP 413)
and reports `export_timeout` (HTTP 503) when preparing one takes over 20
seconds. A slow network can also hit the server's 30-second write timeout. For a
large history, use a database backup instead.

## Backups and restore

`herma serve --backup-dir DIR` writes a snapshot of the database into `DIR` at
startup, every six hours (`--backup-every`, minimum `5m`) and on a graceful
shutdown, skipping it when nothing changed. The interval is wall-clock time: a
machine that slept past it takes a snapshot within a minute of waking. It keeps
the newest 14 snapshots (`--backup-keep`, minimum `1`) and never touches other
files in the folder.
`--backup-every` and `--backup-keep` require `--backup-dir`, and `herma serve`
refuses to start if `DIR` is missing, not a directory or not writable. Point
`DIR` at a folder your sync tool already copies off the machine: herma uploads
nothing itself.

Each snapshot, `herma-YYYYMMDDTHHMMSSZ.sqlite3` (UTC), is a complete, checked copy
of records and history written while the service keeps running. Snapshots
contain no credentials and are not encrypted, so choose a folder you would trust
with the project's notes.

`herma backup status` shows whether backups are enabled, the folder, interval and
keep count, the last success, the last error and whether backups are `stale` (no
success for twice the interval). An idle store whose snapshot is current is not
stale. Sessions also get a one-line warning at startup when backups are enabled
and stale.

Give each database its own backup folder. On a new machine, run `herma restore`
before starting `herma serve --backup-dir` (or `herma service start --backup-dir`):
herma refuses to serve a database that has fewer revisions than the newest
snapshot in the folder, and tells you to restore or pick another
folder. If the macOS service runs on the machine you are restoring on, stop it
with `herma service stop` first.

To restore after losing the machine:

```sh
herma init
herma restore /path/to/synced/herma-backups
herma serve --backup-dir /path/to/synced/herma-backups
# or, on macOS: herma service start --backup-dir /path/to/synced/herma-backups
herma identity add session-a
```

`herma restore SNAPSHOT|DIR [--db PATH] [--replace]` picks the newest snapshot that
passes its checks when given a folder. It refuses to run while a server answers
on the socket next to the credentials file (pass the same `--socket` if the
server used a custom one). It refuses to overwrite an existing database, or a
leftover `-wal` or `-shm` file, unless you pass `--replace`, which moves the
current files aside as `*.before-restore-YYYYMMDDTHHMMSSZ` instead of deleting
them. If a restore fails after moving files aside, the error lists them. Restore
never touches credentials: issue new agent tokens and give them to remote
sessions.
