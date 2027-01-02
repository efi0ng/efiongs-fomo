---
paths:
  - internal/machinedir
  - internal/secretfile
  - internal/fmplace
  - internal/githubapp/settings.go
---
# factory folders

## What it is
Where the Factory keeps its own files on one computer, shared by every project built there, and the one lookup that reads its settings and secrets. A project keeps its own files and names only them.

* `internal/machinedir`: the base folder and its subfolders, for every Factory program. The base is `efiongs-fomo` in the local app data folder on Windows (`AppData\Local` under the user folder when `LOCALAPPDATA` is unset), `~/Library/Application Support/efiongs-fomo` on a Mac, `efiongs-fomo` in `$XDG_CONFIG_HOME` or `~/.config` on Linux (a relative `XDG_CONFIG_HOME` or `XDG_CACHE_HOME` is ignored: the home default is used). The host file `host.toml` (beside `secrets`, not in it; `/etc/efiongs-fomo` or `%ProgramData%\efiongs-fomo` as its machine-wide place, read when the user's is absent) marks a Factory host ([fomo-agents](fomo-agents.md)). Subfolders: `secrets` (`settings.env`, `secrets.env`, `secrets.<identity>.env`, `settings.<identity>.env`), `logins` (model logins), `ci` (this computer's CI box logins), `backup`, `keys` (target accounts' keys, `keys/<target>`, and the key files filled from the ops repository) and `state/<program>` (`monitor`, `linear`, `needs-you`, `dev-pod`, and `model-login-switch.json`). Downloads go to the cache folder: `cache` in the base on Windows, `efiongs-fomo` in the user's cache folder elsewhere (`suites` for the launcher, `agents` for the package, `programs` for the pinned `sops`).
* What a machine holds, each with whether it may be removed and whether to back it up. Back up the secrets (privately, outside every repository); everything else is made again or fetched again.
  * `secrets/` (`settings.env`, `secrets.env`, `secrets.<identity>.env`, `settings.<identity>.env`), written by the owner or filled from the ops repository by `ci-box computer set-up` ([ci-box](ci-box.md)). Do not remove. Back up.
    * `settings.<identity>.env` holds an identity's values that are no secret. `GITHUB_AGENT_CLIENT_ID` and `GITHUB_AGENT_APP_KEY_FILE` are an agent identity's GitHub App, not the Factory's settings: they never go in a shared file (`settings.env`, `secrets.env`), which every identity reads. A pod or an account with one agent and no identity file holds them in its shared files. A program that must act as that App runs through `plan as-app` ([plan](plan.md)), which gives it a token: nobody passes it a client id or the key's path.
  * The Floor manager's place, `~/.config/efiongs-fomo/pm/` in the home folder on every system (not under the base: `internal/fmplace`): `pm.toml`, `page.md`, `notes.md` the developer writes, a `.env` that holds only an identity name (`FOMO_IDENTITY=agent-one`, never a secret, so the folder is no entry of the deny list), and what `fomo-agents fm setup` writes and places (`factory.toml`, `.fomo/`, `.fomo-bin/fomo`; [fomo-agents](fomo-agents.md)). Do not remove: `pm.toml`, `page.md`, `notes.md` and `.env` are the developer's. Back up those four.
  * `host.toml`: the host file, beside `secrets/` and not in it; marks the computer as a Factory host and may name its own Factory package. Written by `fomo-agents host set` and the Factory's set-ups, never by hand or from a checkout. Removing it returns the account to the product's range. No backup.
  * `logins/`: the model logins; the Monitor renews the ChatGPT login there. Removing it means signing in again. No backup: a copy goes stale.
  * `ci/`: this computer's CI box logins and keys (its own broker keys `*.nk`, `computer_ssh_key` and the `age.key` that opens the ops repository's secrets among them, which never leave it), its `pod-pool.toml` and `cistore.toml` for the server and, where `dev-pod`'s `feed_dir` names it, the feed records (`dev_pod_feed-<name>.json`). Removing it stops the CI box and the Monitor's pod readings until `computer set-up`, `add` and `box push` list new keys. No backup: its keys are made anew (`ci-box computer set-up`, then `add` and `box push`, [ci-box](ci-box.md)).
  * `keys/<name>`: the key files `ci-box computer set-up` fills from the ops repository ([ci-box](ci-box.md)). Made again by it.
  * `keys/<target>`: the target accounts' SSH keys (with each key's `.pub`), the default `key_file` of a machine file's target. `dev-pod target new-account` writes `keys/<user>` there too (its PowerShell script, not through `machinedir`), and its entry names it as `key_file`, since a machine's `ssh_key_file` comes before the default. Removing one locks the target out until its key is made again. No backup.
  * `accounts/<user>/` (Windows only): the old place of a `new-account` key (`ssh_key`, `ssh_key.pub`, `known_hosts`), outside the deny rules. Still used where a target's `key_file` names it; nothing writes it now. Move the key and its `.pub` to `keys/<user>` and `keys/<user>.pub` by hand, change `key_file`, then remove the folder (its `known_hosts` is not needed).
  * `denylist`: the private words, filled from the ops repository. Made again by `ci-box computer set-up`.
  * `backup/`: a move's backups, written by hand; nothing in the Factory writes it. Remove once the move is checked. It is itself a backup.
  * `state/linear`: the Linear token, fetched again from the login. Safe to remove. No backup.
  * `state/needs-you/<source>`: the locks and what was typed. Safe to remove when no `needs-you` runs; typed text not yet sent is lost. No backup.
  * `state/dev-pod/pods`: the record of this user's pods, which `drop` needs when the pool does not answer. Remove only with no pod rented. No backup.
  * `state/model-login-switch.json`: the paid-key switch; a missing file is off. Safe to remove. No backup.
  * `state/monitor`: the Monitor's `window.json`, `switches.json` (missing: updates on, paid key off), `update.json`, `ready-<pid>` files, `account-sessions.json`, `logs/` (`monitor.log` and the buttons' command logs), the web view's profile, and its releases, `releases/<tag>/monitor[.exe]` (the newest three are kept, and those running or just left). Safe to remove with the Monitor stopped; without `releases` the Monitor must be installed again. No backup.
  * The cache folder: `suites/<tag>` (the launcher's downloads, one per suite, never pruned), `factory-range` (the Factory's range as `install` last read it, which `run` uses) and `agents` (the package's releases and branch clones; at most three releases of a repository are kept, the placed one and any used in the last hour first). Safe to remove: each is downloaded again on first use. No backup.
  * The settings files, outside the base on Windows: `dev-pod.toml` and `monitor/monitor.toml` in `efiongs-fomo` in the user's config folder. Written by the owner. Do not remove. Back up.
  * The Monitor's start entry: `Factory Monitor.lnk` in the Start menu's Programs on Windows, `~/Applications/Factory Monitor.app` on a Mac, none on Linux. Made again by installing the Monitor. No backup.
  * The old places in `Removed` below, and the old suite cache: `v0.*` folders directly in the cache root, which on Windows is the base itself (`%LOCALAPPDATA%\efiongs-fomo\v0.*`). An old folder is still used while it exists and its new one does not, so remove it only once its new one exists; the `v0.*` folders are never read and are safe to remove.
* `machinedir.Prefer(new, old)`: for a default that moved, the old folder while it exists and the new one does not. Nothing is moved, copied or deleted by the Factory.
* `internal/secretfile` (`lookup.go`): `Resolve` reads every layer now; a later layer wins and an empty value is unset (an empty assignment replaces nothing, within a file as across files: `secretfile.Parse` and `Load`, so every caller). On Windows environment names (also `LOCALAPPDATA`) and file keys match in any case (`machinedir.Lookup`, `machinedir.Fold`): the names in the checkout's `.env` that say who and where (`FOMO_IDENTITY`, the pointers) too, and two spellings in one file are one key, its last nonempty assignment. Order: the base's `secrets` files (`BaseFiles`: `settings.env`, `secrets.env`, `secrets.<FOMO_IDENTITY>.env`, `settings.<FOMO_IDENTITY>.env`; the last two are the identity's own); the checkout's `.env`; the project's files (every `SETTINGS_FILE` path, else the program's own default settings file, then `SECRETS_FILES`, or the paths a command line gave, which replace only `SECRETS_FILES`); the process environment. `SETTINGS_FILE`, `SECRETS_FILES` and `FOMO_IDENTITY` come from the environment, else the `.env`. A relative path in a pointer from the `.env` is taken from the checkout's folder; one from the environment or a command line, from the current folder. `Values.Get` is a value, `Values.Identity` who the lookup was made for, `Values.Own` a value as the identity's own files have it (no caller reads `FOMO_IDENTITY` or those files again), `Values.SecretsFiles` the project's secrets files for a program that reads them itself; `Lookup` is `Resolve` for a checkout with nothing else given.
* `FOMO_IDENTITY` is a name, never a path: a value holding a path separator, `.` or `..` is refused, wherever `secretfile.BaseFiles` is used, the Monitor included (`secretfile.CheckIdentity` is the one check, shared with the Monitor's per-project `identity`). `secretfile.WithIdentity` gives one command's environment with `FOMO_IDENTITY` set, never changing the process's own: the [monitor](monitor.md) sets it per command. `plan new` copies it into a worktree's `.env`.
* `internal/githubapp/settings.go`: the GitHub App's client id, key file and owner login for `plan` (`submit`, `credential`, `runs`, `as-app`), `landing watch`, `review`, `pages` and `dev-pod`, through `Resolve`. Where the identity's own files name a client id, the lookup's must be that one, else it refuses, naming the identity and the setting (every program that signs in through this reader; the Monitor and `ci-box` do not). With no identity, or none of its files naming an App, any layer's App is taken. A clone `dev-pod` makes (`cmd/dev-pod/target.go`) is anonymous only when no App is set (`NotSetError`); any other refusal stops it.

## Runs on
Windows, Mac and Linux, in every Factory program.

## Used by
Every program with a default folder or a secret: [fomo](fomo.md) (cache), [linear](linear.md), [monitor](monitor.md), [needs-you](needs-you.md), [dev-pod](dev-pod.md), [fomo-agents](fomo-agents.md) (cache, deny rules), [review](review.md) (the paid-key switch), [ci-box](ci-box.md), [cistore](cistore.md) (`progress`, `cistore`) and [plan](plan.md).

## Touches
The user's folders and the process environment. It reads the files and writes none.

## Gotchas
* The settings files stay in `efiongs-fomo` in the user's config folder: `dev-pod.toml` at its top and `monitor.toml` in its `monitor` subfolder. On Windows that folder is the roaming one, apart from the base; on a Mac and Linux it is the base itself, so `dev-pod.toml` sits beside the subfolders and `monitor/` is one more subfolder of the base, a name no `machinedir` subfolder takes.
* A refusal of a file names the file and the line, never a value; a file that is not there adds nothing.
* A project's own file may still set a Factory key, and wins over the base's files, so a project keeps working until its own move to the base.
* A checkout's `.env` is below the project's files: a stale key left in a worktree's `.env` never beats the rotated one in a secrets file.
* A default that moved is found in its old place while that exists, so a secret is never written in a new folder before the owner's deny rules cover it ([fomo-agents](fomo-agents.md) writes them for the base's folders); the paid-key switch file has no old-place fallback (a missing file is off).
* This repository tracks its own `.claude/settings.json` and `opencode.json`, which name the same folders (and the Linear token folders) for sessions started in its clone, where `settings` has not written the owner's account. A new folder under the base that holds a secret is added to `machinedir` and to both files.

## Avoid
* A per-program rule for a Factory default folder: take it from `machinedir`.
* A copy of the settings and secrets lookup in a program: call `secretfile.Resolve`.

## Removed
The folders `efiongs-fomo-monitor`, `efiongs-fomo-linear`, `needs-you` (in the user's cache folder), `fomo-agents` (cache), the settings folder's `dev-pod`, and the paid-key switch in the cache folder's `efiongs-fomo`: each default is now under the base or the cache folder, as above, and the old one is used while it exists and the new one does not (downloads start afresh). The per-program copies of the lookup in `cibox`, `githubapp`, `linear`, `progresslog` and `cistore`.

## Quality
* **What matters most:** security (no secret is shown, copied or written outside the deny rules), then reliability (the right key from the right layer), then compatibility on Windows, Mac and Linux.
* **Evidence a change needs:** tests of the order, the empty-value rule, the identity refusal and that no refusal carries a value, built from files the test writes; the `platform` job runs `machinedir` and `secretfile`.
* **Only the owner checks:** the move of a project's own files into the base; rotating a credential an agent printed.
