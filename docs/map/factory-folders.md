---
paths:
  - internal/machinedir
  - internal/secretfile
  - internal/githubapp/settings.go
---
# factory folders

## What it is
Where the Factory keeps its own files on one computer, shared by every project built there, and the one lookup that reads its settings and secrets. A project keeps its own files and names only them.

* `internal/machinedir`: the base folder and its subfolders, for every Factory program. The base is `efiongs-fomo` in the local app data folder on Windows (`AppData\Local` under the user folder when `LOCALAPPDATA` is unset), `~/Library/Application Support/efiongs-fomo` on a Mac, `efiongs-fomo` in `$XDG_CONFIG_HOME` or `~/.config` on Linux (a relative `XDG_CONFIG_HOME` or `XDG_CACHE_HOME` is ignored: the home default is used). Subfolders: `secrets` (`settings.env`, `secrets.env`, `secrets.<identity>.env`), `logins` (model logins), `ci` (this computer's CI box logins), `backup`, `keys` (target accounts' keys, `keys/<target>`) and `state/<program>` (`monitor`, `linear`, `needs-you`, `dev-pod`, and `model-login-switch.json`). Downloads go to the cache folder: `cache` in the base on Windows, `efiongs-fomo` in the user's cache folder elsewhere (`suites` for the launcher, `agents` for the package).
* `machinedir.Prefer(new, old)`: for a default that moved, the old folder while it exists and the new one does not. Nothing is moved, copied or deleted by the Factory.
* `internal/secretfile` (`lookup.go`): `Resolve` reads every layer now; a later layer wins and an empty value is unset (an empty assignment replaces nothing, within a file as across files: `secretfile.Parse` and `Load`, so every caller). On Windows environment names (also `LOCALAPPDATA`) and file keys match in any case (`machinedir.Lookup`, `machinedir.Fold`). Order: the base's `secrets` files (`BaseFiles`: `settings.env`, `secrets.env`, `secrets.<FOMO_IDENTITY>.env`); the checkout's `.env`; the project's files (every `SETTINGS_FILE` path, else the program's own default settings file, then `SECRETS_FILES`, or the paths a command line gave, which replace only `SECRETS_FILES`); the process environment. `SETTINGS_FILE`, `SECRETS_FILES` and `FOMO_IDENTITY` come from the environment, else the `.env`. `Values.Get` is a value, `Values.SecretsFiles` the project's secrets files for a program that reads them itself; `Lookup` is `Resolve` for a checkout with nothing else given.
* `FOMO_IDENTITY` is a name, never a path: a value holding a path separator, `.` or `..` is refused, wherever `secretfile.BaseFiles` is used, the Monitor included (`secretfile.CheckIdentity` is the one check, shared with the Monitor's per-project `identity`). `secretfile.WithIdentity` gives one command's environment with `FOMO_IDENTITY` set, never changing the process's own: the [monitor](monitor.md) sets it per command. `plan new` copies it into a worktree's `.env`.
* `internal/githubapp/settings.go`: the GitHub App's client id, key file and owner login for `plan submit`, the landing and `plan credential`, through `Resolve`.

## Runs on
Windows, Mac and Linux, in every Factory program.

## Used by
Every program with a default folder or a secret: [fomo](fomo.md) (cache), [linear](linear.md), [monitor](monitor.md), [needs-you](needs-you.md), [dev-pod](dev-pod.md), [fomo-agents](fomo-agents.md) (cache, deny rules), [review](review.md) (the paid-key switch), [ci-box](ci-box.md), [cistore](cistore.md) (`progress`, `cistore`) and [plan](plan.md).

## Touches
The user's folders and the process environment. It reads the files and writes none.

## Gotchas
* The settings files (`dev-pod.toml`, `monitor.toml`) stay in the user's config folder, which is the roaming one on Windows, apart from the base there; on a Mac and Linux they share the base's parent folder name, and no settings file has a subfolder's name.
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
