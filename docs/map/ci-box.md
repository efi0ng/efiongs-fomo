---
paths:
  - cmd/ci-box
  - internal/cibox
  - internal/privatefile
  - internal/tomlstrict
  - internal/tsauth
---
# ci-box

## What it is
The program that builds, sets up, stops and checks a project's CI Droplet: the server that tests and lands its pull requests. One program, `cmd/ci-box`, over `internal/cibox`; this card holds what exists now (`status`, the Droplet's `set-up` and `memory`), and each later command of the plan adds its part.

* **Settings** (`internal/cibox`, `settings.go`, `load.go`): the project's facts are in one TOML file, named by the `[ci_box] settings` key of its `factory.toml` (a path inside the project). `Load` reads it with `internal/tomlstrict` (an unknown key or a missing required one is refused by name, before anything is made) and the `[landing]` table beside it through `landing.Load`, so nothing is said twice. Its tables: `[droplet]`, `[users]`, `[folders]`, `[services]`, `[programs]`, `[pool]`, `[daemon]`, `[pc]`, `[secrets]`, `[settings]`, `[trial]`, `[[sweep]]`, and the optional `[pages]`. `[daemon]` holds what the daemon's file says that no other table does (the project as owner/name, its log-store place, the secrets key of the App's client id, the pinned tools besides `landing`, the progress command, the session bot's login and email, the project's list of review repositories); a `[[sweep]]` names its `job` and `task`. The map audit's two spend caps are not settable keys.
* **The computer's values** (`computer.go`): a secret or setting by name from the files the project's `.env` (or the process environment) names: `SETTINGS_FILE` (else the file below the user's local folder that `[pc] settings_file` names) and `SECRETS_FILES`, a later file winning, the process environment over all. A refusal names a file and a line, never a value.
* **`status [--name N] [--config F]`** (`internal/cibox/status`): the Droplet's line (`<name>: down`, or up with size, region, since, uptime and cost), then for the live Droplet `tooling:` (the daemon's `tools.json`) and each `[[sweep]]`'s line, then `serve:` and `bucket key:`, `jobs:`, `swap:`, `broker:`, `pool:` and, with `[pages]`, `pages:`. A trial name has no tooling, sweep or pages line. Exit 0 done, 1 any failure, 2 a bad command line. The lines and their order are those the Services Monitor and the owner read.
* **`set-up [--target BRANCH] [--trial] [--config FILE]`** (`internal/cibox/setup`): the Droplet's one-shot, run as root from the release's own copy (refused to anyone else). In order: the users (broker, daemon, scope step); the put-back list read before anything changes (the sudo drop-in, the job service's file, the daemon's file, the daemon's start-path copy of `landing`, `landing`, `review`: each with its owner and mode, and one that is there and cannot be read fails the set-up); the pinned programs (`landing` and `review` tried three times and required, `pod-pool` required when none is there, `cistore`, `job-runner`, `needs-you` said and kept when they cannot be had; nats-server by the sha-256 of the program, never run); the pool's limit lines and the store's `[keys]`, each leaving the box's other lines; the job and needs-you service files; the sudo rule (checked by `visudo` in a staged name first); the git settings and host key; every file's owner and mode (`own`: only files that are there); the landing clone and the daemon user's tool cache (each said, never fatal); the daemon's check; the service files, written last; which start at boot and which restart; the memory timer started; the swap file, said and never fatal. The daemon's file (`daemon.go`) is built from the Factory's own `daemon.Host` types, encoded by the TOML library, written before `own` and checked by the program's own `daemon check` (up to three tries, as the daemon's user with the start path's copy of `landing`; then once for the whole file, whose review-desk lines are said and never fatal) before its service is written. With no App client id or key a new box says it waits and has no daemon file or service; a box that has the daemon's service fails the set-up before anything changes. A trial's daemon service is written when its file can be, never enabled and never checked. A failure puts back the units this run wrote and the put-back list. After a successful set-up, last and never failing it, the agents' pages (`pages.go`, only with `[pages]`): their user and folders, and, with the read key, the pinned Caddy (version and SHA-512 are constants in `caddy.go`), a Caddyfile that lets in only the one login the box's settings name (anyone else, and everyone when it is unset, not a login or the key is gone, gets a 403), the service, the pull timer and the `tailscale serve` route, within 120 s and the unit's own limit, saying one line on any failure. Every host effect goes through `setup.Host` and `setup.Fetcher`; `setup/settest` is the fake the tests use. It needs no `HOME` (root's cache when none), and the provisioning service file it writes sets one for the launcher. Prints `provision ok`, or `provision failed: ...` and exit 1.
* **`memory [--proc DIR] [--passwd FILE] [--now N]`** (`internal/cibox/memory`): one JSON line from `/proc` (memory, swap, load, processors, memory pressure, and the three processes with the most resident memory by name and user, never a command line), the line the Services Monitor reads from the journal; the memory timer (`[services] memory`) runs it each minute as the daemon user through the release's launcher.
* **Outside calls**, each behind an interface the tests fake: DigitalOcean (`cloud`), the local `tailscale status` and the one peer that is the box (`tailnet`), commands and files over this computer's own `ssh` as root (`remote`), the log store through the pinned `cistore` (`live`), and this computer's pool login (`live`).
* `internal/privatefile` writes a file only its user reads, for the logins and keys this computer keeps: staged beside its place with its final rights before any content, an optional "unchanged since read" check just before the rename, and on Windows an access list of one entry. The dev pod's caller key is written by it too ([dev-pod](dev-pod.md)).
* `internal/tsauth` is the Tailscale control API's token and single-use key calls, shared with [cistore](cistore.md).

## Runs on
Windows, Mac and Linux (the release builds `windows-amd64`, `linux-amd64` and `darwin-arm64`). It needs this computer's `ssh` and `tailscale`. Every path on the box is a Linux path on every system (`path`, never `filepath`); the settings file's box paths must be absolute and clean.

## Used by
The owner and the Services Monitor (which parses `status` and the later commands' lines), and a project's own tooling that runs it, which only changes the command it runs.

## Touches
DigitalOcean's API, Tailscale's control API and the tailnet, the box over ssh, the log store through `cistore`, the broker through the pool client ([pod-pool](pod-pool.md)), and the daemon's own files on the box ([landing-daemon](landing-daemon.md): `tools.json`, its host file).

## Gotchas
* The set-up compares a program with the pinned sha-256 and never runs one it has not checked, so nats-server's replacement is decided by the sha-256 of the installed file (`DefaultNats.MemberSHA256`, of the archive's program), not by `nats-server --version`.
* The set-up does not move the deploy key (a box made before the switch has it in place already), does not place the Factory's package (the project's own script does, before the set-up), and does not run `broker-config` (it makes new logins each run; a start does it once).
* The box is found on the tailnet by name: an online peer named like the Droplet (a stale node of the same name makes Tailscale add `-<n>`), never another machine's name nor an offline twin.
* `status` calls the pool only when this computer's pool settings name this box; logins of another box give one line and no probe.
* A sweep's period is the one the daemon runs with (its own file on the box), not the settings file's staged value; a period that is not a whole number of days is the default of 1, said once.
* The set-up never restarts the daemon's service: its own update does, and a changed unit file takes effect then.
* The ssh host key is not remembered (`KnownHostsPath` in the temporary folder): the tailnet says who is at the address.

## Avoid
* A secret in a command line, an error, a line or a log: a file's content goes through ssh's input, an error names the operation and the status (or exit code), and the box's output is returned beside an error, never inside it.
* `chmod` as the only protection of a private file on this computer: use `privatefile`.
* `filepath` for a path on the box.
* A process's command line in the memory line: the journal and this computer's log keep every line, and a token can be in an argument.
* The pages' read key in the box's secrets file or on a trial box: it goes to its own place on the box, and the pages answer one login only.

## Removed
None known.

## Quality
None known
