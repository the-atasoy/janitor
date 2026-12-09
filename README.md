# janitor

Janitor is a small Go background app that periodically removes old files from configured folders. It runs on Windows, Linux, and macOS, registers itself to start at the next user login, and keeps its configuration and rotating log beside the executable.

## Usage

Place the executable in a user-writable folder (for example `C:\Tools\janitor` or `~/bin`) and create `config.json` beside it. Copy `config.example.json` from the repository as a starting point, then edit its absolute folder paths before running Janitor. Janitor never creates or overwrites the config file.

```text
janitor                 Start in the background and install autostart
janitor --once          Run one sweep immediately and exit
janitor --dry-run       Start normally but only log what would be deleted
janitor --config PATH   Use a different config file
janitor --uninstall     Remove autostart and stop a running instance
janitor --version       Print the version
```

`--dry-run` can be combined with `--once`. The example config uses a Downloads folder, but Janitor never expands paths in a configuration at runtime. The app checks for configuration changes every 60 seconds; a valid change updates the schedule, while an invalid one is logged and the previous configuration remains active.

Logs are written to `janitor.log` beside the executable and rotated at 1 MB with three backups. If the log cannot be created, Janitor writes a startup explanation to `os.TempDir()/janitor-startup-error.log` and exits. If `config.json` is missing or invalid, the error is logged and Janitor exits without changing any config file.

## Configuration

The config contains one global five-field cron schedule and zero or more independent cleanup rules:

```json
{
  "cron": "*/15 * * * *",
  "dryRun": false,
  "rules": [
    {
      "name": "cyberark-rdp",
      "enabled": true,
      "folders": ["C:/Users/you/Downloads"],
      "extensions": [".rdp"],
      "minAge": "2h",
      "deleteMode": "trash",
      "recursive": false
    },
    {
      "name": "old-archives",
      "enabled": true,
      "folders": ["C:/Users/you/Downloads", "C:/Users/you/Desktop"],
      "extensions": [".zip", ".7z"],
      "minAge": "720h",
      "deleteMode": "permanent",
      "recursive": true
    }
  ]
}
```

- `cron` uses local time and standard five-field cron syntax.
- Each rule needs a unique `name`, an `enabled` flag, absolute `folders`, a non-empty `extensions` whitelist, a `minAge` accepted by Go's duration parser (such as `2h` or `15m`), `deleteMode` (`trash` or `permanent`), and a `recursive` flag. Folders are non-recursive unless enabled.
- Extensions are exact, case-insensitive matches. Use `"*"` explicitly to match any file; this broad rule logs a warning. Directories, symlinks, and non-regular files are never deleted.
- Folder paths must be absolute and are not expanded. Do not use `~`, environment variables, placeholders, or relative paths. Repeated folders in one rule are removed during validation.
- The file must have been older than `minAge`, based on the later of its creation and modification times when creation time is available.
- Windows accepts forward slashes in JSON paths, as shown above. If using backslashes, escape each one, for example `"C:\\Users\\you\\Downloads"`.

The initial sweep runs after a short startup delay; subsequent sweeps follow `cron`. Failed folders or individual file operations are logged without stopping other rules.

## Uninstall

Run `janitor --uninstall`. This removes the login autostart entry and requests that a running instance stop. Configuration and logs are retained.

## Limitations

- Autostart runs at user login, not at boot.
- The executable path is stored in the autostart entry. If you move it, run it once from its new location to update that entry.
- There is no automatic restart if the process is killed; it returns at the next login.
- The executable must be in a user-writable folder, not `Program Files` or another protected location, because it writes its config and log beside itself.
- To update, replace only the executable. Keep your user-created `config.json`; the example `config.example.json` is only a starting point.
- The binary is unsigned. Corporate endpoint security may flag an unsigned binary that registers itself for autostart.
- Trash mode leaves files recoverable. For sensitive files (including CyberArk `.rdp` files that may contain session data), `permanent` is safer.
- Absolute folder paths make a configuration non-portable between operating systems.
- On Linux, moving a file to trash on a different filesystem is not supported; Janitor logs an error and keeps the file.
- On macOS, protected folders such as Downloads, Documents, and Desktop may require granting Full Disk Access to the binary. That grant is tied to the binary's path and signature.

## Build

Go 1.22 or later is required. Cross-compile with:

```sh
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-H=windowsgui -s -w" -o janitor.exe .
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o janitor-linux .
GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o janitor-macos-arm64 .
GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o janitor-macos-amd64 .
```

Run `go vet ./...` to validate the source.
