# pages changelog

## 0.1.2

Starts its programs through the Factory's command starter, so a program started by one with no console window opens none. Nothing else changes.

## 0.1.1

The suite's shared dependency list changed (the Monitor's window libraries were added), which gives every tool a new version number. What this tool does has not changed.

## 0.1.0

New tool `pages`, the pages client in Go, run as `.fomo-bin/fomo pages` once the pin names it: `publish FILE --to ISSUE/NAME.html|.md`, `remove ISSUE/NAME.html` and `list [ISSUE]`, with the links, error lines and exit codes (0, 1, 2 usage, 3 not published) of the Python client it replaces. It reads `efiongs-fomo-pages.toml` as before; `{checkout}` is filled in a `credential_helper`, `{python}` is not (a helper that names it exits 3). Runs on Windows, Mac and Linux with no Python. `pages --version` prints the tool's version and the suite's. A `remove` that cannot delete the page exits 3 ("cannot remove the page"), where the Python client crashed with exit 1.
