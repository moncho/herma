# Set up herma on one machine

When you finish, herma runs in the background on your Mac, and every new
Claude Code and Codex session starts with the principles you approve.

A *principle* is a short rule about how agents should work, such as "say what
you checked". Agents propose principles; you, the *reviewer*, accept the ones
you want. Only accepted principles reach your sessions.

You need macOS, Go 1.27 or later, and a checkout of
[herma](https://github.com/moncho/herma). For Linux, or to install without Go,
see [installing herma](../reference/server.md#installing).

## 1. Install herma

From the checkout:

```sh
sudo make install
```

This copies `herma` to `/usr/local/bin`, which belongs to root on most Macs.
Check it:

```sh
herma version
```

```text
herma v0.4.0
```

## 2. Create your identities

```sh
herma init
```

```json
{
  "agent": "local-agent",
  "credentials": "/Users/YOU/.config/herma/credentials.json",
  "reviewer": "owner",
  "status": "created"
}
```

This creates two identities in `~/.config/herma`. `owner` is you, the reviewer:
only it can accept a proposal. `local-agent` is what your agents use. Commands
run as `local-agent` unless you pass `--identity owner`.

## 3. Start the service

```sh
make service-start
```

herma now runs in the background, restarts if it fails and starts again each
time you log in. Check that it answers:

```sh
herma status
```

```json
{
  "backup": {
    "enabled": false
  },
  "bound": false,
  "identity": "local-agent",
  "review": {
    "knowledge": 0,
    "principles": 0,
    "kinds": 0,
    "pending_kind_changes": 0,
    "total": 0
  },
  "role": "agent",
  "server": "ok",
  "version": {
    "client": "v0.4.0",
    "server": "v0.4.0"
  }
}
```

`"server": "ok"` means it is running. Backups are off for now;
[back up and restore](back-up-and-restore.md) turns them on.

## 4. Load your principles into every session

```sh
herma hook install --client both
```

This adds a session hook to Claude Code and Codex, so it runs in every folder.
In Claude Code it also adds a herma status line. Use `--client claude` or
`--client codex` if you use only one.

The output ends with `permission_advice`. Follow it: it keeps agents from
reading the reviewer's token.

In Codex, open `/hooks` once and trust the herma hook. Then start a new
session in each client.

## Check that it worked

Propose a principle as an agent would, review it, and accept it:

```sh
herma create --kind principle --title 'Say what you checked' \
  --body 'End each task by naming the checks you ran.' --sources 'setup test'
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

Run the command on the last line. Then start a new Claude Code session: the
principle is in `~/.claude/rules/herma/global-principles.md`, and the status
line reads `herma ✓ · backup off`. In Codex it is in the herma block of
`~/.codex/AGENTS.md`.

To try it without keeping it, reject it afterwards:
`herma --identity owner reject RECORD_ID --reason 'setup test'`.

## If something goes wrong

- **`connection refused` or "not running or reachable".** The service is not
  running. Run `make service-status`, then `make service-start` again. Your
  data stays on disk; do not run `herma init` again.
- **`herma init` says the file exists.** You already have identities. Keep
  them and go on to step 3.
- **`make service-start` says "Run herma init first".** Run step 2.
- **`make service-start` fails with "Permission denied".** It installs herma
  again before starting it, and `/usr/local/bin` belongs to root. Do its other
  two steps yourself, without `sudo`:

  ```sh
  make service-plist
  launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/local.herma.plist
  ```
- **The status line shows `herma ✗`.** Its message says why; see
  [status line states](../reference/claude-plugin.md#status-line).
- **Codex sessions get no principles.** Trust the hook in `/hooks`, then start
  a new session.
- **You installed with `go run`.** The hook points at the binary it was
  installed with, so install with `sudo make install` and run step 4 again.

For every option these steps leave out, see
[session hooks](../reference/sessions.md) and [the server](../reference/server.md).

Next: [give a repository its own principles](repository-principles.md),
[review what agents propose](review-proposals.md), or
[add another machine](add-another-machine.md).
