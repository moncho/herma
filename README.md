# herma

A shared, reviewed ethos for your agents.

Agents forget you between sessions, and each tool and each project learns your
preferences separately, if at all. herma keeps one memory for all of them: the
principles you approve about how agents should work, and reviewed knowledge
about each project. Every Claude Code and Codex session, in any folder and
including agents spawned by other agents, loads your principles when it
starts, and agents propose new ones as they learn how you work.

## A day with herma

You open Claude Code in the morning. The session starts with your principles
already loaded, among them "Say what you checked", so the agent ends its work
by listing the tests it ran.

At noon you tell the agent "don't put dates in status updates". It proposes
that as a new principle, and your status line now reads
`herma ✓ · 1 to review · backup 3h`.

In the evening you run `herma review`, read the proposal and accept it with
the command review prints. Tomorrow's sessions, in Claude Code and in Codex,
keep dates out of status updates without being told again.

## Why herma

- **Only you decide what agents learn.** Agents propose; nothing reaches a session until you accept it.
- **Every agent, every machine.** Other machines join with an invite, any agent can use it over MCP, and your reviewer token works only on the server's own machine.
- **Small and local.** One Go binary and one SQLite file: no hosted account, database server or model API key.

## Quickstart

With Go 1.27 or later:

```sh
go install github.com/moncho/herma/cmd/herma@latest   # into $(go env GOPATH)/bin; keep that on your PATH
herma setup            # identities, background service, and the hook for Claude Code and Codex
herma project bind     # in a repository: give it its own principles and index
herma review           # see what agents propose
```

Without Go, unpack a [release archive](https://github.com/moncho/herma/releases/latest)
and put `herma` on your PATH.

On Linux, `herma setup` does everything except start the background service:
keep `herma serve` running yourself, or under your service manager.
[Set up herma on one machine](docs/guides/set-up-one-machine.md) walks through
these steps and how to check them.

## Documentation

Guides, reference and design notes: [docs](docs/README.md).

## License

[MIT](LICENSE)
