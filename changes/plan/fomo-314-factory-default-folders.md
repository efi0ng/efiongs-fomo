MINOR
Settings and secrets are read from the Factory's own folder first: the base's `secrets` folder holds `settings.env`, `secrets.env` and `secrets.<FOMO_IDENTITY>.env` (the identity is a name, never a path; `plan new` copies it into a worktree's `.env`). The checkout's `.env`, the files `SETTINGS_FILE` and `SECRETS_FILES` name, and the environment follow, each beating the one before; an empty value is unset and replaces nothing. A set `SETTINGS_FILE` no longer replaces the Factory's file, and `--secrets-file` replaces only the project's `SECRETS_FILES`.

A project with no key table still gets its pointers and `FOMO_IDENTITY` in the new worktree's `.env`.
