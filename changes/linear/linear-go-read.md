MINOR
New tool `linear`, the Linear client in Go, run as `.fomo-bin/fomo linear` once the pin names it. This first version reads: `team`, `check-setup`, `show`, `list` and `milestones`, with the same options, text and `--json` as the Python client it replaces. It finds its login as that client does (environment, the files SECRETS_FILES names, the file SETTINGS_FILE names, `.env` in the current folder) and shares its token cache. Output is UTF-8 on every system.

`list` gains opt-in options: `--open` (not Done or Canceled), `--all-pages`, `--full` (description, url, createdAt, status type, first 50 comment bodies) and a repeatable `--label` where every label must match. Without them it is unchanged: one page of at most 100.
