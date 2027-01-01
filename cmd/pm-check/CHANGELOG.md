# pm-check changelog

## 0.3.1

- Built with the module's new requirements (age and terminal input, for `ci-box computer`); nothing in what it does changes.

## 0.3.0

Also reads `settings.<identity>.env` from the Factory's secrets folder, after `secrets.<identity>.env` and winning over it; nothing needs to move; on Windows, a name in the checkout's `.env` and two spellings of a name in one file now match in any case.

## 0.2.6

The lists of open issues now leave out Duplicate issues, as they do Done and Canceled.

## 0.2.5

A relative `SETTINGS_FILE` or `SECRETS_FILES` path written in a checkout's `.env` is now read from that checkout's folder, not from the folder the command runs in. Absolute paths and paths set in the environment are as before.

## 0.2.4

No change in what it does: the settings folder `~/.config/efiongs-fomo/pm/` now comes from the one function `fomo-agents fm` uses too.

## 0.2.3

No change in what it does: it imports packages that gained the Factory host file's place and reader (`machinedir.HostFiles`, `agentconf.ReadHost`).

## 0.2.2

pm-check reads the newest 100 runs on a product's default branch instead of 20, so a red daily run stays in view.

## 0.2.1

The shared identity check moved into the secrets package; no change in behaviour.

## 0.2.0

The default folders are the Factory's own, under one machine folder (`efiongs-fomo` in the local app data folder on Windows, in the user config folder elsewhere); an older folder is used while it exists and the new one does not. Downloaded programs start afresh in the Factory's cache folder. `AFT_CACHE` and every path setting still win.

## 0.1.4

The Linear client this tool imports gained `file-advisories`. What this tool does has not changed.

## 0.1.3

Starts its programs through the Factory's command starter, so a program started by one with no console window opens none. Nothing else changes.

## 0.1.2

The suite's shared dependency list changed (the Monitor's window libraries were added), which gives every tool a new version number. What this tool does has not changed.

## 0.1.1

A failed program's `FAILED` reason is its first `fatal:` or `error:` line when stderr has one, not git's closing advice ("and the repository exists.").

## 0.1.0

New tool `pm-check`: the PM's check as one read-only command that runs on Windows, Mac and Linux (`fomo pm-check`). It reads `~/.config/efiongs-fomo/pm/pm.toml` (the products to watch, the checkout whose Linear login is used, and optionally the Needs you list's settings file) and prints the Herdr sessions, the Needs you list, the dev pods, each default branch with its failed workflows, the open pull requests and the Linear lists. A part it cannot read says `FAILED` and why; the others still print. It also says when `page.md` or `notes.md` beside `pm.toml` is over its limit. It is the new command, to take over the PM's check from the PowerShell script of the workflow package.
