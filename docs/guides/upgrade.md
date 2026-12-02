# Upgrade

Every machine runs the newest herma release, and the server and clients agree
on the version.

## 1. See what is new

```sh
herma upgrade --check
```

```json
{
  "installed": "v0.3.0",
  "release": "v0.4.0",
  "upgraded": false
}
```

Read the [release notes](https://github.com/moncho/herma/releases) before you
go on: they say when an upgrade changes the database.

## 2. Upgrade each client machine

On every machine that only connects to the server:

```sh
herma upgrade
```

Use `sudo herma upgrade` when herma is in a folder that belongs to root, such
as `/usr/local/bin`.

It downloads the release, checks it and replaces the installed herma. It also
refreshes the Claude Code plugin.

## 3. Upgrade the server machine

Last, on the machine that runs the server:

```sh
herma upgrade
herma service restart
```

The second command restarts the service, which keeps running the old version
until then.

## Check that it worked

```sh
herma status
```

`"version"` shows the same release for `"client"` and `"server"`. The Claude
Code status line shows `server vX ≠ vY` while they differ.

## If something goes wrong

- **The upgrade fails.** The installed herma stays as it was. Fix the cause
  the error names and run it again.
- **The status line still shows `server vX ≠ vY`.** Restart the service on the
  server machine, or upgrade the machine that is behind.
- **A session says its hook predates the current version.** Run
  `herma hook install` again on that machine.

How the download is checked, `--version` and the `--plugin` option are in
[the server reference](../reference/server.md#upgrading-in-detail).
