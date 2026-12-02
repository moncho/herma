# Add another machine

Sessions on another machine, such as a laptop, get the same principles, index
and Claude Code status line as the machine that runs the herma server.
Reviewing stays on the server machine.

The *server machine* runs the herma server; the *client machine* is the one
you are adding. Each client machine gets its own *identity*: a name and token
the server knows it by.

You need the server set up as in
[set up herma on one machine](set-up-one-machine.md), and a tunnel that makes
its port reachable from the client machine, such as Tailscale Serve in front
of `127.0.0.1:8765`. The steps use `https://herma.example.ts.net` for its
address.

## 1. Invite the machine

On the server machine:

```sh
herma identity add laptop --invite https://herma.example.ts.net
```

Run it yourself in a terminal: herma prints an invite nowhere else, so an
agent that runs commands for you doesn't see it by accident. The output's `invite` is one line starting with
`herma-invite:`. It holds the new identity's token, so treat it like a password: send it to yourself
privately, for example through a password manager, not a chat or an email.

## 2. Install herma on the client machine

Install it as in step 1 of
[set up herma on one machine](set-up-one-machine.md#1-install-herma). Don't
run `herma setup` there.

## 3. Join

On the client machine:

```sh
herma join
```

Paste the invite line and press Enter. herma checks it with the server, stores
the identity in `~/.config/herma/credentials.json`, readable by you alone, and
installs the session hook for Claude Code and Codex with the server's address.

To bind a repository on this machine, run `project bind` from its root with
`--url` and `--identity`, as the output's `next` line shows, or as in
[give a repository its own principles](repository-principles.md).

## Check that it worked

```sh
herma --url https://herma.example.ts.net --identity laptop status
```

The output shows `"server": "ok"`, `"identity": "laptop"` and
`"role": "agent"`. Start a new Claude Code session: the status line reads
`herma ✓`.

To skip the two flags in your own commands, add
`export HERMA_URL=https://herma.example.ts.net` and
`export HERMA_IDENTITY=laptop` to your shell profile.

## Remove a machine

On the server machine:

```sh
herma identity revoke laptop
```

The machine and its invite lose access within a few seconds. On the client
machine, `herma uninstall` removes the hook and plugin.

## If something goes wrong

- **`herma join` can't reach the server.** Check that the tunnel is up on the
  server machine and that the invite's address is the one clients use.
- **"not a herma invite" or "the invite is damaged".** The line was cut or
  changed. Copy the whole line again.
- **"the server knows this token as …".** The invite names a different
  identity than its token. Make a new invite.
- **The invite leaked.** Revoke the identity on the server machine and invite
  the machine again under a new name.
- **`reviewer_requires_socket`.** Reviewer commands work only on the server
  machine. Review there.
- **A cloud session can't keep a credentials file.** Give it `HERMA_URL` and
  `HERMA_TOKEN` instead; see [remote clients](../reference/server.md#remote-clients).
- **An agent can't run herma at all.** Connect it over MCP instead; see
  [the MCP endpoint](../reference/api.md#mcp-endpoint).

To move the server itself to another machine, see
[back up and restore](back-up-and-restore.md#move-the-server-to-another-machine).
