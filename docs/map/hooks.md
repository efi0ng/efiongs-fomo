---
paths:
  - cmd/hooks
  - internal/githooks
---
# hooks

## What it is
The Factory's git hooks for any project, asked for by a `[hooks]` table in its `factory.toml` (`cmd/hooks/README.md`: the keys, placeholders and an example).

* `hooks on [DIR]` (`on.go`) writes `pre-commit`, `commit-msg`, `pre-push`, `post-checkout` and `post-merge` into `<common git dir>/hooks`, which every worktree of the clone shares. A hook file is the Factory's by its line `# fomo-hooks: placed by ...`; `on` replaces such a file and no other, changes no git setting, and writes nothing when it refuses. It refuses while `core.hooksPath` is set for any worktree, and warns when the main checkout has no launcher.
* `plan new` ([plan](plan.md)), `dev-pod up` and `dev-pod target setup` ([dev-pod](dev-pod.md)) run it, by the clone's own launcher, for a project with the table. `fomo-agents install` only says when the hooks are off, a hook file git skips as not executable included ([fomo-agents](fomo-agents.md)).
* A hook runs `<main checkout>/.fomo-bin/fomo hooks run <event>`: every worktree uses the main checkout's launcher, pin and `[hooks]` table, with itself as the worktree.
* `pre-commit`, `commit-msg` and `pre-push` run the Factory's scans (`internal/githooks/scan`), then the table's steps; every part reports before the refusal. gitleaks always; private terms (`aft.denylist` or `AFT_DENYLIST`) and `users.noreply.github.com` addresses where the table turns them on.
* `post-checkout` (a branch checkout) and `post-merge` run `fomo-agents install` in the worktree when its `factory.toml` has an `[agents]` table; when the pinned one fails, the newest suite's.
* `internal/githooks/repo` is what the other tools ask of a clone (where its folders are, whether it declares hooks, whether they are on), apart from the scans, so they do not carry them.

## Runs on
Linux, macOS and Windows (Git's `sh`), with git 2.36 or newer and gitleaks 8.30.1 or newer on the path.

## Used by
Every project with a `[hooks]` table. This repository still runs its own `.githooks` ([commit-hooks](commit-hooks.md)).

## Touches
`<common git dir>/hooks`, the project's `factory.toml`, the clone's launcher, the denylist file.

## Gotchas
* A project with `[hooks]` also needs `[agents]`: placing puts the launcher the hooks run.
* The clone's git folder must be `<main>/.git`: the hook files find the main checkout from their own place.
* Commit and push fail closed (no launcher, no `[hooks]` table in the main checkout, a pin without `hooks`, an unreadable input, a tool that cannot run); `post-checkout` and `post-merge` only warn.
* A branch cannot try its own hook change by committing it: the main checkout's table is read.
* "New" commits are those on no remote-tracking ref. An annotated tag's message and tagger are checked even with no new commit.
* A term on a `#` line kept by `-m` or `-F` passes at commit and is refused at push.
* Only `#` marks a message comment; with another `core.commentChar` git's comment lines are checked too, which is stricter.
* A refusal names the file, so a secret in a file's own name is shown.
* With `noreply_identity`, an unpushed commit made by GitHub's web flow is refused.
* A repository's own gitleaks settings and ignore file count.
* gitleaks is the one on the path, with the hooks' own minimum (`scan.MinGitleaks`), apart from the pin in `internal/devpod/pins/pins.toml`.
* The scans and the steps keep git's own variables (a commit of some files has its own `GIT_INDEX_FILE`); `repo.Git` and the placing clear them.
* **A bad release:** move the pin back in the main checkout, `.fomo-bin/fomo pin <last good suite>`, whose pin every hook uses. The next branch checkout or merge there places over it; what lasts is an exact `[agents] package` of the last good package release in the main checkout's `factory.toml` (on a Factory host, `fomo-agents host set --package`), then `fomo-agents install`. It works only for a suite that has `hooks`: one from before it refuses every commit. Removing the Factory's hook files turns the hooks off, and is the owner's decision.

## Avoid
* `--no-verify`, or a change to `core.hooksPath`, to get a commit through.

## Removed
None known.

## Quality
Not assessed.
