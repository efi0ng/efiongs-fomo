MINOR

New tool `pages`, the pages client in Go, run as `.fomo-bin/fomo pages` once the pin names it: `publish FILE --to ISSUE/NAME.html|.md`, `remove ISSUE/NAME.html` and `list [ISSUE]`, with the links, error lines and exit codes (0, 1, 2 usage, 3 not published) of the Python client it replaces. It reads `efiongs-fomo-pages.toml` as before; `{checkout}` is filled in a `credential_helper`, `{python}` is not (a helper that names it exits 3). Runs on Windows, Mac and Linux with no Python.
