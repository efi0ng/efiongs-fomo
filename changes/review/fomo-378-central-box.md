MINOR
`review answer` reads a daemon file whose `[update]` table names the Factory's release folder (`release`), or whose project of a product box has `periods`.

`review answer` takes a repository's own deploy key from the daemon file's `[[reviews.repo]]` (`deploy_key_file` with `ssh_command`): its checkout and its review use that key and no other repository's.

The marks `@DEV_BOT@` and `@DEV_EMAIL@` in a repository's review settings are filled from its own `factory.toml` (`dev_bot`, `dev_bot_id`, default branch) where the daemon file has no value. A repository whose settings keep one of the daemon's marks unfilled is now refused by name, not read with the mark as a login.
