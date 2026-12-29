# tm-gatus

A small, stateless, read-only Go CLI that checks macOS Time Machine and reports to [Gatus](https://github.com/TwiN/gatus) external endpoints. Run it hourly from launchd or cron. Gatus handles alerts, reminders, recovery and missing heartbeats.

Two checks are reported on every run **while a Time Machine destination is mounted**:

| Check | Endpoint | Reported as |
|---|---|---|
| Disk availability | `disk.endpoint` | success (a destination is mounted) |
| Backup freshness | `backup.endpoint` | success if the newest completed backup on any destination is within `maxAge`, failure if older or none exists |

**When no destination is mounted, nothing is reported at all.** A backup disk that is often unplugged is not an incident, so there is no instant failure. Gatus notices the silence through each endpoint's heartbeat timeout, and keeps track of when the last success arrived. Set the heartbeat interval to how long a disk may stay disconnected before you want an alert (see `gatus.example.yaml`). The disk endpoint therefore only ever receives successes; its alert is the heartbeat.

It needs no root and no Full Disk Access, uses only the Go standard library, and never starts backups, mounts disks, or modifies preferences or snapshots.

## Build and install

```sh
./build.sh               # builds dist/arm64/tm-gatus and dist/amd64/tm-gatus,
                         # and copies this Mac's one to ./tm-gatus
                         # GO="pkgx go" ./build.sh  to build through pkgx
sudo install -m 755 tm-gatus /usr/local/bin/tm-gatus
tm-gatus init            # creates the config file if missing, then sends a first success to Gatus
tm-gatus --dry-run       # check it
tm-gatus install         # run it hourly (see Scheduling)
```

### Releases (GitHub Actions)

`.github/workflows/ci.yml` runs `go vet` and `go test` on every push to `main`, on pull requests, and on demand (Actions tab, "Run workflow"). Pushing a tag that starts with `v` also builds a release. See "Making a release" below.

After the tests pass, the workflow runs `build.sh` and publishes a GitHub Release for the tag containing `tm-gatus_<tag>_darwin_arm64.tar.gz`, `tm-gatus_<tag>_darwin_amd64.tar.gz` and `SHA256SUMS`. It refuses to release a tag that isn't on `main`. If a release goes wrong, delete the release and the tag (locally and on GitHub) and tag again.

Install a release on a Mac (use `gh` or `curl`; a browser download adds a quarantine flag that blocks the unsigned binary, which `xattr -d com.apple.quarantine tm-gatus` clears):

```sh
gh release download v0.1.1 --repo chmac/tm-gatus --pattern '*darwin_arm64.tar.gz' --pattern SHA256SUMS
shasum -a 256 -c SHA256SUMS --ignore-missing
tar -xzf tm-gatus_v0.1.1_darwin_arm64.tar.gz
sudo install -m 755 tm-gatus /usr/local/bin/tm-gatus
```

The binaries are built without cgo and are not code-signed or notarised. Name resolution still uses the macOS system resolver, so `.local` (mDNS) and split-DNS hostnames work for `gatus.url`.

### Making a release

There is no version number in the code. The version is the git tag, and a tag push is the whole release process.

1. Commit everything and push `main`. Wait for the CI run on `main` to go green.
2. Pick the next version ([semver](https://semver.org): `vMAJOR.MINOR.PATCH`). See the latest with:
   ```sh
   git describe --tags --abbrev=0
   ```
   Bump PATCH for fixes (`v0.1.0` to `v0.1.1`), MINOR for new features (`v0.2.0`), and MAJOR for breaking changes such as an incompatible config format (`v1.0.0`).
3. Tag the current commit and push the tag:
   ```sh
   git tag -a v0.1.1 -m "What changed"
   git push origin v0.1.1
   ```
4. Watch the `release` job on the repo's Actions tab. When it finishes, the release appears under Releases with the tarballs and `SHA256SUMS`.

Use an annotated tag (`-a`, so `git describe` counts it) and tag a commit that is on `main`; the workflow refuses to release a tag on any other commit. To redo a release, delete the GitHub release and the tag (`git push origin --delete v0.1.1 && git tag -d v0.1.1`) and tag again. Never reuse a version number that was released and installed somewhere.

### Versions

The version comes from git tags: `git tag -a v0.1.0 -m "..."` on a release commit. `build.sh` stamps `tm-gatus --version` with `git describe`: `v0.1.0` exactly on the tag, `v0.1.0-3-gec4f2cc` three commits after it, with `-dirty` appended for uncommitted changes. A plain `go build` without the stamp reports `dev`.

## Configuration

### Creating it: `tm-gatus init`

`tm-gatus init` asks for each setting and writes `~/.config/tm-gatus/config.json`:

| Question | Default |
|---|---|
| Gatus base URL | none. Scheme, host and port only, e.g. `http://monitor:8080` (a proxy subpath like `https://example.com/gatus` is fine). No `/api/...` path: tm-gatus appends `/api/v1/endpoints/<endpoint>/external` itself, and such URLs are rejected. |
| Gatus token (typed hidden) | none. One token is used for both checks, so both Gatus external endpoints must be configured with this same `token` |
| Disk availability endpoint | `tm_<hostname>-connected` |
| Backup freshness endpoint | `tm_<hostname>-fresh` |
| Maximum backup age | `24h` |

Each answer is validated as you give it and re-asked if wrong. The directory is created mode `0700` and the file `0600`, as it holds the token. `--config <path>` writes elsewhere. Answers can also be piped in, one per line, for scripted setup (the token is then not hidden).

### Registering with Gatus (the first report)

While no backup disk is mounted `tm-gatus` reports nothing, so a brand-new endpoint would never receive anything and Gatus would have nothing to time out. To avoid that, `init` ends by sending one `success=true` to both endpoints. This makes them exist in Gatus and starts their heartbeat clock. It also tests the setup straight away: a wrong token (401) or a mistyped endpoint name (404) fails now, not weeks later. The success is a placeholder, not a measurement.

`init` is safe to run repeatedly:

- **Config missing:** it asks the questions above and writes the file.
- **Config exists:** it is validated and kept (an invalid one is reported, and `--force` recreates it); `--force` also recreates a valid one.
- **Then it registers.** Run from a terminal it asks `(y/n)` first, default yes; `--yes` skips the question. With no terminal (a script) it just sends. `--no-register` skips this step. If sending fails, the config is kept and `init` exits `2`.

Registering resets the heartbeat clock each time, so don't run `init` on every provisioning run. A re-run after a long disconnection would hide the missing reports.

### Provisioning with chezmoi

chezmoi writes the config file from a template, so `init` finds it, keeps it, and registers. Use a `run_once_` script so it runs once per Mac, for example `run_once_after_tm-gatus.sh.tmpl`:

```sh
#!/bin/sh
tm-gatus init --yes  # config comes from the chezmoi template; this registers with Gatus
tm-gatus install   # runs hourly via launchd
```

(`run_onchange_` instead re-runs it whenever the script's contents change, such as after you edit it.)

The endpoint names are Gatus endpoint keys, `<group>_<name>`: they must match the `external-endpoints` in your Gatus config (see `gatus.example.yaml`).

### Format

JSON, default `~/.config/tm-gatus/config.json` (see `config.example.json`, or provision it with chezmoi). Unknown keys are rejected. `maxAge` uses Go duration syntax (`24h`, `90m`; there is no `d` unit, use `168h`).

## Usage

```sh
tm-gatus                          # run checks and report to Gatus
tm-gatus --config /path/to/config.json
tm-gatus --dry-run                # run checks, print results, no HTTP requests
tm-gatus init                     # create the config if missing, then register with Gatus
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

- `0`: all checks passed and reports were delivered, or no destination was mounted so nothing was reported
- `1`: a destination is mounted and the backup is too old or missing (the failure was reported)
- `2`: configuration, execution or reporting error (health could not be determined or reported). This takes precedence over `1`.

A check that cannot be evaluated (for example `plutil` fails) is **not** reported to Gatus as a failure; the Gatus heartbeat timeout will flag it. If the mount state itself can't be determined, nothing is reported.

With `--dry-run` or when no destination is mounted, the results are still printed, followed by `No destination is mounted: nothing reported to Gatus.`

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

**Both endpoints must use the same token.** `tm-gatus` has a single `gatus.token` and sends it with both reports, so set the same `token:` on the disk and freshness endpoints in Gatus; a mismatch gets a 401 on one report and exit code `2`. A separate token per Mac is fine.

See `gatus.example.yaml`: two external endpoints per Mac, a heartbeat interval and 168h (seven day) reminder intervals. The endpoint key is `<group>_<name>`.

The heartbeat interval is your tolerance for a disconnected disk, because that is the only time reports stop: with `72h`, Gatus raises the alert when no success has arrived for three days. Choose it per endpoint if you like; for example a shorter one on the freshness endpoint is pointless, as it is only reported while a disk is connected. Note that a Mac that is off or asleep also stops reporting, and is treated the same way.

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
