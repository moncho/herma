# Back up and restore

herma copies its database into a folder your sync tool already backs up, such
as iCloud Drive, so you can rebuild it on a new machine.

A *snapshot* is one complete copy of the database: every record and its
history. Snapshots hold no credentials, and they are not encrypted, so pick a
folder you would trust with your agents' notes.

## 1. Choose a folder

Create a folder that only this herma uses:

```sh
mkdir -p "$HOME/Library/Mobile Documents/com~apple~CloudDocs/herma-backups"
```

## 2. Let herma read iCloud Drive

macOS keeps background services out of iCloud Drive until you allow it. In
System Settings → Privacy & Security → Full Disk Access, add
`/usr/local/bin/herma`. Skip this step for a folder outside iCloud Drive.

## 3. Restart the service with backups on

```sh
make service-start BACKUP_DIR="$HOME/Library/Mobile Documents/com~apple~CloudDocs/herma-backups"
```

herma takes a snapshot now, every six hours, and when it stops, and keeps the
newest 14.

## Check that it worked

```sh
herma backup status
```

```json
{
  "enabled": true,
  "dir": "/Users/YOU/Library/Mobile Documents/com~apple~CloudDocs/herma-backups",
  "every": "6h0m0s",
  "keep": 14,
  "last_success": {
    "at": "2026-12-02T17:55:37.182557Z",
    "file": "herma-20261202T175537Z.sqlite3"
  },
  "stale": false
}
```

The folder holds a file like `herma-20261202T175537Z.sqlite3`, and the Claude
Code status line shows the backup's age, such as `herma ✓ · backup 3h`.

## Restore on a new machine

Install herma as in [set up herma on one machine](set-up-one-machine.md#1-install-herma),
wait for your sync tool to bring the folder over, then:

```sh
herma init
herma restore "$HOME/Library/Mobile Documents/com~apple~CloudDocs/herma-backups"
make service-start BACKUP_DIR="$HOME/Library/Mobile Documents/com~apple~CloudDocs/herma-backups"
```

`herma restore` picks the newest snapshot that passes its checks. `herma init`
creates new tokens, so give each client machine a new identity, as in
[add another machine](add-another-machine.md).

## Move the server to another machine

1. Stop the service on the old machine: `make service-stop`.
2. On the new machine, install herma and restore, without `herma init`:
   `herma restore FOLDER`.
3. Copy the old machine's credentials file,
   `~/.config/herma/credentials.json`, privately to the same place on the new
   machine, so your clients keep working.
4. Start the service with `make service-start BACKUP_DIR=FOLDER`, and point
   the tunnel at the new machine.

## Keep a readable copy

To save every record and its history as JSON, for reading or for another
tool:

```sh
herma export > knowledge-export.json.tmp &&
  mv knowledge-export.json.tmp knowledge-export.json
```

The export holds no credentials, but treat it as private. herma can't import
it back; restore from a snapshot instead.

## If something goes wrong

- **The service does not start, and `server.log` says the folder holds a
  snapshot with more revisions than the database.** Run `herma restore` on that
  folder first, or pick another folder.
- **`server.log` says herma is still waiting on the folder.** Grant Full Disk
  Access as in step 2. A newly built herma may need it again.
- **`herma restore` refuses because a server is running.** Run
  `make service-stop` first.
- **`herma restore` refuses to overwrite the database.** Add `--replace`: it
  keeps the current files aside instead of deleting them.
- **`"stale": true`, or `backup 2d ⚠` in the status line.** No snapshot
  succeeded lately. `herma backup status` shows the last error.
- **`make service-start` fails with "Permission denied".** See
  [set up herma on one machine](set-up-one-machine.md#if-something-goes-wrong),
  and add `BACKUP_DIR=…` to `make service-plist`. Stop the running service
  first with `launchctl bootout gui/$(id -u)/local.herma`.

Intervals, retention, file names and the export limits are in
[the server reference](../reference/server.md#backups-and-restore).
