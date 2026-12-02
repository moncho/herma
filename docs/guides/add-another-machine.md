# Add another machine

Sessions on another machine, such as a laptop, get the same principles, index
and Claude Code status line as the machine that runs the herma server.
Reviewing stays on the server machine.

The *server machine* runs `herma serve`; the *client machine* is the one you
are adding. Each client machine gets its own *identity*: a name and token the
server knows it by.

You need the server set up as in
[set up herma on one machine](set-up-one-machine.md), and a tunnel that makes
its port reachable from the client machine, such as Tailscale Serve in front
of `127.0.0.1:8765`. The steps use `https://herma.example.ts.net` for its
address.

## 1. Create the machine's identity

On the server machine:

```sh
herma identity add laptop --client-file ~/laptop-credentials.json
```

```json
{
  "client_file": "/Users/YOU/laptop-credentials.json",
  "credentials": "/Users/YOU/.config/herma/credentials.json",
  "identity": "laptop",
  "message": "The running server loads new identities within a few seconds. Move the client file to the other machine privately and delete it here.",
  "role": "agent",
  "status": "created"
}
```

The client file holds only the new identity, readable by you alone.

## 2. Move the file to the client machine

On the client machine, create herma's folder:

```sh
mkdir -p ~/.config/herma && chmod 700 ~/.config/herma
```

Copy the file there privately, for example with `scp`, as
`~/.config/herma/credentials.json`, and keep it readable by you alone:

```sh
chmod 600 ~/.config/herma/credentials.json
```

Then delete `~/laptop-credentials.json` on the server machine.

## 3. Install herma on the client machine

Install it as in step 1 of [set up herma on one machine](set-up-one-machine.md#1-install-herma).
Don't run `herma init` or start a service here.

## 4. Load your principles into its sessions

```sh
herma --url https://herma.example.ts.net --identity laptop hook install --client both
```

To bind a repository on this machine, run `project bind` from its root with
the same two flags, as in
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

The machine loses access within a few seconds.

## If something goes wrong

- **"not running or reachable".** The client can't reach the server. Check
  that the tunnel is up on the server machine and that `--url` names it.
- **`identity "laptop" is not in the credentials file`.** The file is not at
  `~/.config/herma/credentials.json`, or you named another identity.
- **`reviewer_requires_socket`.** Reviewer commands work only on the server
  machine. Review there.
- **A cloud session can't keep a credentials file.** Give it `HERMA_URL` and
  `HERMA_TOKEN` instead; see [remote clients](../reference/server.md#remote-clients).
- **An agent can't run herma at all.** Connect it over MCP instead; see
  [the MCP endpoint](../reference/api.md#mcp-endpoint).

To move the server itself to another machine, see
[back up and restore](back-up-and-restore.md#move-the-server-to-another-machine).
