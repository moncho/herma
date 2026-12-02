# The Claude Code plugin

In the Claude Code CLI, a plugin built into herma adds a herma status line and
two read-only tools. The status line shows, in every folder:

## Status line

| State | Text |
| --- | --- |
| Healthy, nothing to review | `herma ✓ · backup 3h` |
| Proposals waiting | `herma ✓ · 2 to review · backup 3h` |
| Backup stale | `herma ✓ · backup 2d ⚠` |
| Backups disabled | `herma ✓ · backup off` |
| No successful backup yet | `herma ✓ · backup none` |
| `herma status` failed | `herma ✗` and the first line of the error |
| Identity is not an agent | `herma ✗ ROLE identity refused`, such as `herma ✗ read-only identity refused` |
| Options not from user settings | `herma ✗ herma options must come from user settings` |

Backup ages show as minutes under an hour, hours under two days, then days. The
line refreshes at session start, every 60 seconds and after each herma tool call, and
a toast appears when herma becomes unreachable, its backup turns stale, or the
number of proposals to review rises (`herma: N new proposal(s) to review`).

## Tools

The tools are `mcp__herma__recall` (a query of up to 500 characters, up to 20
results, optionally including proposals) and `mcp__herma__get` (one record by ID).
They are registered only in a bound checkout when the identity is an agent,
unlike the status line. If
herma cannot be launched, the tool call returns an error.

## Principles kept current

The plugin also keeps a running session's principles current. Once a minute
it runs `herma hook refresh`, which rewrites the rules files as the session
hook does and reports the principles that changed since the session last heard
of them; the changed principles then reach the model with the next prompt, so a
principle accepted mid-session applies without a restart. Codex sessions, and
Claude sessions without the plugin, pick changes up at their next session start.

## Session and model

The plugin tells herma which session and model it writes for: it sets
`HERMA_SESSION` and `HERMA_MODEL` for every command the session runs, so the
records the model writes through `herma` carry them (see
[records](records.md#who-wrote-a-change)).

## Check before a commit

Before a `git commit` in a bound checkout, the plugin runs
`herma hook peers`, which lists the open tasks in the project that other
sessions changed since this session last looked. When there are any, the
commit is held once: the model reads the list and runs the commit again, which
then goes through. Writes that report no session, such as Codex's, count as
another session's. The check pulls from the change feed only at that moment,
and a herma that cannot answer within six seconds lets the commit through.

## The review-principles workflow

The plugin also carries the `/herma:review-principles` workflow. It reviews a
diff (the current branch against the default branch plus uncommitted work, or
the git range or PR reference given as its argument) against the accepted
principles a code change can break, with one reviewer per changed file, then has
one agent per finding try to refute it. It returns the findings that survive,
the refuted ones with reasons, and any file or finding it could not check. It
writes nothing to herma or GitHub.

## What installation writes

`herma hook install --client claude` (or `both`) installs the plugin after the
hook. It writes the plugin built into herma to `plugins/claude` in the data folder,
adds that folder to `env.CLAUDE_CODE_PLUGIN_DIRS` in `~/.claude/settings.json`
(dropping any other folder holding a herma plugin, so only one loads), writes
`pluginConfigs.herma.options` (`herma`, the herma executable; `credentials`, the
credentials path; `identity`; and `url`, the server URL from `--url` or
`HERMA_URL`), and allows `mcp__herma__recall` and `mcp__herma__get` under
`permissions.allow`. Everything else in the file is kept, and repeating the
command adds nothing twice. `herma upgrade` refreshes the plugin, and `herma upgrade --plugin` does only
that. To work on the plugin itself, set `HERMA_CLAUDE_PLUGIN_DIR` to a
checkout's `plugins/claude` and herma registers that folder instead; if it is
missing, the command fails after installing the hook. With `HERMA_TOKEN`
set, the plugin step is skipped, because the plugin needs a credentials file;
on another machine, use a client file instead (see
[remote clients](server.md#remote-clients)).
A symlinked `~/.claude` or `settings.json` is refused.

## Options

The plugin reads its options from user settings only. If project or local
settings give different ones, or the `herma` or `credentials` path is not absolute,
it shows `herma ✗ herma options must come from user settings` and runs nothing. It
runs herma with exactly these options, clearing `HERMA_TOKEN`, `HERMA_IDENTITY`,
`HERMA_CREDENTIALS`, `HERMA_SOCKET` and `HERMA_URL` from its environment, so it uses the
agent identity and server you installed with. It shows an error instead of
registering tools if that identity turns out not to be an agent.

## Removing herma from Claude Code and Codex

```sh
herma uninstall
```

It stops the background service (macOS), removes herma's SessionStart entry
(its command ends in `# herma-managed:session-start:v2`) from
`~/.claude/settings.json` and from `hooks.json` in the Codex home, removes the
plugin from `~/.claude/settings.json` (its folder in
`env.CLAUDE_CODE_PLUGIN_DIRS`, the `pluginConfigs.herma` entry and the two
`mcp__herma__` rules), deletes `~/.claude/rules/herma/global-principles.md`,
the lines from `<!-- herma:principles:start` to `<!-- herma:principles:end -->`
in `AGENTS.md` in the Codex home, and `plugins/claude` in the data folder.
Everything else in those files stays, and running it again changes nothing.

It keeps the data folder (`~/.config/herma` unless `HERMA_DIR` names another),
with your identities and records; delete it to remove them too. Bound
repositories keep `.herma-project.json` and `.claude/rules/herma/`; delete them
where you no longer want herma.

## herma status

The status line reads `herma status`, which you can also run yourself, in a
bound checkout or not:

```sh
herma status
```

```json
{
  "backup": {
    "age_seconds": 10800,
    "enabled": true,
    "last_success_at": "2026-10-05T09:00:00Z",
    "stale": false
  },
  "bound": true,
  "identity": "local-agent",
  "project_id": "PROJECT_ID",
  "review": {"knowledge": 1, "principles": 1, "kinds": 0, "pending_kind_changes": 0, "total": 2},
  "role": "agent",
  "server": "ok",
  "version": {"client": "v0.3.0", "server": "v0.3.0"}
}
```

Outside a bound checkout it reports the same fields with `"bound": false` and no
`project_id`. With backups disabled,
`backup` is `{"enabled": false}`; before the first successful backup,
`age_seconds` and `last_success_at` are absent. `version.server` is absent when
the server is too old to report it.
