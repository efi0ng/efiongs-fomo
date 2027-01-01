MINOR

- `ci-box computer set-up` fills a computer from the ops repository: settings, secrets, keys, the private words, the Monitor's project list with its daily limits, and the pointer to the box file; an old `needs-you` copy in `~/.local/bin` is replaced.
- New: `ci-box computer set`, `import`, `remove`, `status`, `check` and `recovery-key`. `computer add` re-encrypts the secrets for the new list; its line now carries an `age=` key.
- `import` writes a name new to the readable `settings/` only when `--plain` names it.
