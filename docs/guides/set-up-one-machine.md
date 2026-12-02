# Set up herma on one machine

When you finish, herma runs in the background on your Mac, and every new
Claude Code and Codex session starts with the principles you approve.

A *principle* is a short rule about how agents should work, such as "say what
you checked". Agents propose principles; you, the *reviewer*, accept the ones
you want. Only accepted principles reach your sessions.

You need macOS and Go 1.27 or later. For Linux, or to install without Go, see
[installing herma](../reference/server.md#installing).

## 1. Install herma

```sh
go install github.com/moncho/herma/cmd/herma@latest
```

This puts `herma` in `$(go env GOPATH)/bin`, usually `~/go/bin`, with no `sudo`.
Check it:

```sh
herma version
```

```text
herma v0.5.1
```

## 2. Set it up

```sh
herma setup
```

This does three things, and says what each one did:

- It creates two identities in `~/.config/herma`. `owner` is you, the
  reviewer: only it can accept a proposal. `local-agent` is what your agents
  use. Commands run as `local-agent` unless you pass `--identity owner`.
- It starts herma in the background. It restarts if it fails and starts again
  each time you log in.
- It adds a session hook to Claude Code and to Codex, for each one installed
  here, so it runs in every folder. In Claude Code it also adds a herma status
  line.

Its output shows `"server": "ok"` once herma answers. The `hook` part
includes `permission_advice`. Follow it: it keeps agents from reading the
reviewer's token.

In Codex, open `/hooks` once and trust the herma hook. Then start a new
session in each client.

## Check that it worked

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

Now propose a principle as an agent would, review it, and accept it:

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

- **`"server"` says it is not answering yet.** herma may still be starting.
  Run `herma status` in a few seconds. If it still fails, run
  `herma service status` and read `server.log` in `~/.config/herma`.
- **`connection refused` or "not running or reachable" later on.** The service
  stopped. Run `herma service start`. Your data stays on disk; don't delete
  `~/.config/herma`.
- **The hook part says `skipped`.** Neither `~/.claude` nor `~/.codex` exists.
  Install Claude Code or Codex, then run `herma setup` again.
- **The status line shows `herma ✗`.** Its message says why; see
  [status line states](../reference/claude-plugin.md#status-line).
- **Codex sessions get no principles.** Trust the hook in `/hooks`, then start
  a new session.
- **`herma: command not found`.** `$(go env GOPATH)/bin` is not on your PATH.
  Add `export PATH="$(go env GOPATH)/bin:$PATH"` to your shell profile.
- **`herma setup` says it is a temporary build.** You ran it with `go run`.
  Install it as in step 1 and run `herma setup` again.

Running `herma setup` again is safe: it keeps what is already there, and on a
machine that joined another server it starts nothing. To remove
herma, run `herma uninstall`; it keeps your identities and records.

For every option these steps leave out, see
[session hooks](../reference/sessions.md) and [the server](../reference/server.md).

Next: [give a repository its own principles](repository-principles.md),
[review what agents propose](review-proposals.md), or
[add another machine](add-another-machine.md).
