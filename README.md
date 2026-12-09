# janitor

Janitor is a small Go background app that periodically removes old files from configured folders. It runs on Windows, Linux, and macOS, registers itself to start at the next user login, and keeps its configuration and rotating log beside the executable.

## Usage

Place the executable in a user-writable folder (for example `C:\Tools\janitor` or `~/bin`) and create `config.json` beside it. Copy the matching platform example from the repository (`config.example.windows.json`, `config.example.linux.json`, or `config.example.macos.json`), then edit its absolute folder paths before running Janitor. Janitor never creates or overwrites the config file.

```text
janitor                 Start in the background and install autostart
janitor --once          Run one sweep immediately and exit
janitor --dry-run       Start normally but only log what would be deleted
janitor --config PATH   Use a different config file
janitor --uninstall     Remove autostart and stop a running instance
janitor --version       Print the version
```

`--dry-run` can be combined with `--once`. The platform examples use Downloads and Desktop folders, but Janitor never expands paths in a configuration at runtime. The app checks for configuration changes every 60 seconds; a valid change updates the schedule, while an invalid one is logged and the previous configuration remains active.

Logs are written to `janitor.log` beside the executable and rotated at 1 MB with three backups. If the log cannot be created, Janitor writes a startup explanation to `os.TempDir()/janitor-startup-error.log` and exits. If `config.json` is missing or invalid, the error is logged and Janitor exits without changing any config file.

## Configuration

The config contains one global five-field cron schedule and zero or more independent cleanup rules. The example files are valid JSON; JSON does not support comments, so use this key reference to understand each setting.

| Key | Meaning |
| --- | --- |
| `cron` | Required global schedule in local time, using standard five-field cron syntax. One tick sweeps all enabled rules. |
| `dryRun` | Global boolean. When `true`, log matching files without deleting them. The `--dry-run` flag can also force this for the current run. |
| `rules` | List of cleanup rules. Each rule has an independent set of folders and filters. |
| `name` | Required unique rule name, included in log messages. |
| `enabled` | Whether this rule participates in sweeps. |
| `folders` | Required non-empty list of absolute paths to scan. Paths are not expanded; do not use `~`, environment variables, placeholders, or relative paths. Duplicate paths are removed. Replace the example's `you` with your actual account folder. |
| `extensions` | Required non-empty exact extension whitelist, matched case-insensitively (for example, `".rdp"`). Use `"*"` explicitly to match any file; this logs a warning. |
| `minAge` | Required Go duration string such as `"2h"`, `"15m"`, or `"720h"`. A file must be older than this; when available, age uses the later of creation and modification time. |
| `deleteMode` | Required action: `"trash"` moves to the platform trash, while `"permanent"` removes the file without recovery. |
| `recursive` | Whether to scan subfolders. Defaults to `false` when omitted. |

Directories, symlinks/reparse points, and non-regular files are never deleted. Windows accepts forward slashes in JSON paths. If using backslashes, escape each one, for example `"C:\\Users\\you\\Downloads"`.

Use the platform-specific example that matches the OS where Janitor will run. Copy it to `config.json` beside the executable (or pass the path using `--config`):

```sh
cp config.example.linux.json /path/to/janitor/config.json
cp config.example.macos.json /path/to/janitor/config.json
```

On Windows, copy `config.example.windows.json` to `config.json` in the executable folder using File Explorer or PowerShell.

The initial sweep runs after a short startup delay; subsequent sweeps follow `cron`. Failed folders or individual file operations are logged without stopping other rules.

## Uninstall

Run `janitor --uninstall`. This removes the login autostart entry and requests that a running instance stop. Configuration and logs are retained.

## Limitations

- Autostart runs at user login, not at boot.
- The executable path is stored in the autostart entry. If you move it, run it once from its new location to update that entry.
- There is no automatic restart if the process is killed; it returns at the next login.
- The executable must be in a user-writable folder, not `Program Files` or another protected location, because it writes its config and log beside itself.
- To update, replace only the executable. Keep your user-created `config.json`; the platform examples are only starting points.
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
