# hooks changelog

## 0.1.3

- Built with the module's new requirements (age and terminal input, for `ci-box computer`); nothing in what it does changes.

## 0.1.2

No change in behaviour: the reader of `[plan]` this tool is built with also reads `base` on its own.

## 0.1.1

Where the main checkout has no launcher, the hooks and `hooks on` say to run the first-download script. A clone gets the new words when `fomo hooks on` next runs in it; its present hooks work as before.

## 0.1.0

New tool `hooks`: `hooks on [DIR]` places the Factory's git hooks in a clone for every one of its worktrees, when its `factory.toml` has a `[hooks]` table. A commit and a push are scanned for secrets with gitleaks 8.30.1 or newer (git 2.36 or newer), and for private terms and no-reply addresses where the table turns them on; the project's own steps then run. A checkout or a merge places the Factory's files. A project with `[hooks]` also needs an `[agents]` table, which puts the launcher there.
