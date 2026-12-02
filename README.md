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

## Quickstart

On a Mac, from a checkout, with Go 1.27 or later:

```sh
sudo make install                    # put herma in /usr/local/bin
herma init                           # create you (owner, the reviewer) and your agents' identity
make service-start                   # run herma in the background
herma hook install --client both     # load your principles into Claude Code and Codex
herma review                         # see what agents propose
```

[Set up herma on one machine](docs/guides/set-up-one-machine.md) walks through
these steps and how to check them.

## Documentation

Guides, reference and design notes: [docs](docs/README.md).

## License

[MIT](LICENSE)
