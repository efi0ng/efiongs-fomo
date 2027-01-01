# pages changelog

## 0.3.1

- Built with the module's new requirements (age and terminal input, for `ci-box computer`); nothing in what it does changes.

## 0.3.0

No change in behaviour: the GitHub package this tool is built with gained calls the landing daemon uses.

Also reads `settings.<identity>.env` from the Factory's secrets folder, after `secrets.<identity>.env` and winning over it; nothing needs to move; an App whose client id is not the one the identity's own files name is now refused; on Windows, a name in the checkout's `.env` and two spellings of a name in one file now match in any case; a repository asked for by the name it had before a move or rename is now refused.

## 0.2.2

No change in what it does: the shared GitHub package gained a read of workflow runs for `plan runs`.

## 0.2.1

A relative `SETTINGS_FILE` or `SECRETS_FILES` path written in a checkout's `.env` is now read from that checkout's folder, not from the folder the command runs in. Absolute paths and paths set in the environment are as before.

## 0.2.0

A settings file with only `team` now takes the pages repository and address from the machine's `settings.env` keys `PAGES_REPOSITORY` and `PAGES_BASE` (a value in the file still wins). A file that names no `credential_helper` signs in with the new built-in `pages credential` helper, so a worktree needs no `.fomo-bin`. The repository's address and `owner/name` never appear in what `pages` or its helper prints (shown as `<repository>`).

## 0.1.2

Starts its programs through the Factory's command starter, so a program started by one with no console window opens none. Nothing else changes.

## 0.1.1

The suite's shared dependency list changed (the Monitor's window libraries were added), which gives every tool a new version number. What this tool does has not changed.

## 0.1.0

New tool `pages`, the pages client in Go, run as `.fomo-bin/fomo pages` once the pin names it: `publish FILE --to ISSUE/NAME.html|.md`, `remove ISSUE/NAME.html` and `list [ISSUE]`, with the links, error lines and exit codes (0, 1, 2 usage, 3 not published) of the Python client it replaces. It reads `efiongs-fomo-pages.toml` as before; `{checkout}` is filled in a `credential_helper`, `{python}` is not (a helper that names it exits 3). Runs on Windows, Mac and Linux with no Python. `pages --version` prints the tool's version and the suite's. A `remove` that cannot delete the page exits 3 ("cannot remove the page"), where the Python client crashed with exit 1.
