# tm-gatus

A small, stateless, read-only Go CLI that checks macOS Time Machine and reports to [Gatus](https://github.com/TwiN/gatus) external endpoints. Run it hourly from launchd or cron. Gatus handles alerts, reminders, recovery and missing heartbeats.

Two independent checks are reported on every run:

| Check | Endpoint | OK when |
|---|---|---|
| Disk availability | `disk.endpoint` | at least one configured destination is mounted |
| Backup freshness | `backup.endpoint` | the newest completed backup on **any** destination (mounted or not) is within `maxAge` |

It needs no root and no Full Disk Access, uses only the Go standard library, and never starts backups, mounts disks, or modifies preferences or snapshots.

## Build and install

```sh
go build -ldflags "-X main.version=$(git describe --tags --always)" -o tm-gatus .

# Optional universal binary (Apple Silicon + Intel)
GOARCH=arm64 go build -o tm-gatus-arm64 . && GOARCH=amd64 go build -o tm-gatus-amd64 .
lipo -create -output tm-gatus tm-gatus-arm64 tm-gatus-amd64

sudo install -m 755 tm-gatus /usr/local/bin/tm-gatus
mkdir -p ~/.config/tm-gatus
cp config.example.json ~/.config/tm-gatus/config.json   # then edit it
chmod 600 ~/.config/tm-gatus/config.json                # it contains the token
```

## Configuration

JSON, default `~/.config/tm-gatus/config.json` (see `config.example.json`). Unknown keys are rejected. `maxAge` uses Go duration syntax (`24h`, `90m`; there is no `d` unit, use `168h`).

## Usage

```sh
tm-gatus                          # run checks and report to Gatus
tm-gatus --config /path/to/config.json
tm-gatus --dry-run                # run checks, print results, no HTTP requests
tm-gatus install                  # install and enable the hourly launch agent
tm-gatus disable                  # disable and remove the launch agent
tm-gatus --version
tm-gatus --help
```

A missing or invalid config file exits `2` with a message saying what to fix.

```text
Disk availability: OK
  Connected: tb
  Disconnected: ub

Backup freshness: FAIL
  Latest backup: 2026-12-27 14:32:00 CET
  Destination: tb
  Age: 49h 28m
  Maximum age: 24h
```

### Exit codes

- `0`: all checks passed and reports were delivered
- `1`: a check ran and found a problem (unhealthy backup)
- `2`: configuration, execution or reporting error (health could not be determined or reported). This takes precedence over `1`.

A check that cannot be evaluated (for example `plutil` fails) is **not** reported to Gatus as a failure; the Gatus heartbeat timeout will flag it.

## Permissions

No elevated privileges. Both data sources below are readable by a normal user, including from launchd/cron (verified on macOS 26). If a future macOS version restricts the preferences file, `tm-gatus` exits `2` with the `plutil` error; the remedy would then be granting Full Disk Access to the binary.

## Scheduling

### Launch agent (recommended)

```sh
tm-gatus install                      # install, enable and start the hourly agent
tm-gatus install --config /path/to/config.json   # use a non-default config
tm-gatus disable                      # stop the agent and remove it
```

`install`:

- checks your config first and refuses to install if it is missing or invalid;
- writes `~/Library/LaunchAgents/com.chmac.tm-gatus.plist`, pointing at the **absolute path of the binary you ran** (so install the binary somewhere permanent, such as `/usr/local/bin`, before running it, and run `install` again if you move or upgrade it);
- loads it into your login session (`launchctl bootstrap gui/<uid>`), where it runs immediately and then every hour;
- logs to `~/Library/Logs/tm-gatus.log`.

Running `install` again replaces the agent, so it is also how you apply a changed path or config. `disable` unloads the agent and deletes its plist; it is safe to repeat. Neither needs root.

The agent runs only while you're logged in (it is a per-user LaunchAgent, which is what lets it read your config and run unprivileged). Missed runs while the Mac is asleep or logged out are caught by the Gatus heartbeat timeout. Run `install` from a normal desktop terminal session; over plain `ssh` without a login session `launchctl bootstrap` can fail.

Check it with `launchctl print gui/$(id -u)/com.chmac.tm-gatus` and `tail ~/Library/Logs/tm-gatus.log`.

### Cron

Cron works too: `0 * * * * /usr/local/bin/tm-gatus >> /tmp/tm-gatus.log 2>&1`.

## Gatus

See `gatus.example.yaml`: two external endpoints per Mac, a 2h heartbeat (the tool runs hourly, tolerating one missed run) and 168h (seven day) reminder intervals. The endpoint key is `<group>_<name>`.

## How it works, and undocumented Apple interfaces

Nothing here is a documented, stable Apple API. Verified on macOS 26.x; check after major macOS upgrades.

1. **`tmutil destinationinfo -X`** prints an XML plist of all configured destinations (`ID`, `Name`, `Kind`). `MountPoint` appears **only while the destination is mounted**, which is how mounted vs. disconnected is told apart. With no destinations configured the plist is an empty dict. The `-X` output format is not formally documented.
2. **`/Library/Preferences/com.apple.TimeMachine.plist`**, key `Destinations[].SnapshotDates`, is read via `plutil -convert xml1 -o -` (the file is binary and holds `<date>`/`<data>` values, so `plutil -convert json` fails). `SnapshotDates` holds **completed** backups. `AttemptDates` (every attempt, including failures) and `LastBackupActivity` are deliberately ignored: a failed backup run today appears in those but not in `SnapshotDates`. Local APFS snapshots are not included.

Limitations:

- Dates are UTC in the plist and shown in local time.
- `SnapshotDates` is thinned by Time Machine over time, which is harmless as only the newest entry matters.
- The file is maintained by `backupd`; its structure or semantics could change between macOS releases.
- Rejected sources: `tmutil latestbackup` can try to mount the destination, and `tmutil listbackups` fails without Full Disk Access ("Operation not permitted").
- Network (SMB/AFP) destinations are untested; they should appear the same way but this has not been verified.

## Development

```sh
go vet ./... && go test ./...
```

Tests use fixtures in `testdata/` and `httptest` servers; no Time Machine disk is needed.
