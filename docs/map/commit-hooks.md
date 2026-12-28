---
paths:
  - .github/scripts
  - factory.toml
---
# Commit hooks and the denylist

## What it is
The checks that keep secrets and private terms out of this public repository: the Factory's hooks ([hooks](hooks.md)) at commit and push, and the workflows' scans.

* `factory.toml` `[hooks]` turns on `private_terms` and `noreply_identity` beside the secret scan, with no steps of its own. The repository tracks no hook file.
* `.github/scripts/denylist-scan.sh [--required] FILE...`: the workflows' scan. It reads the terms from the `DENYLIST` environment variable (a repository secret) and fails naming only the file, never the term or the line. Without the secret it warns and skips, unless `--required`.
* `.github/scripts/denylist-scan-test.sh`: tries the scan with a made-up term; the `check` workflow runs it.
* `.github/scripts/install-gitleaks.sh`: installs the `GITLEAKS_VERSION` Linux build into `/usr/local/bin` after checking the archive against the release's checksums.

## Runs on
The hooks in a clone where `fomo hooks on` has run, its worktrees included; the scripts on the GitHub runners (`ubuntu-latest`).

## Used by
Every commit and push in such a clone; the `check` workflow (full-history secret and denylist scans, the scan's test) and the release job's scan of the release commit, tag and binaries ([release](release.md)).

## Touches
The denylist file, outside the repository: its path comes from `git config aft.denylist` or `AFT_DENYLIST`, never from a committed default. The terms are one per line, case-insensitive plain text, `#` starts a comment.

## Gotchas
* Turning them on: place the launcher ([A fresh machine](../../cmd/fomo-agents/README.md#a-fresh-machine)), `git config aft.denylist <path>`, `.fomo-bin/fomo hooks on`; `plan new`, `dev-pod up` and `target setup` run the last one. A clone with `core.hooksPath` set runs `git config --unset core.hooksPath` first: where it names a folder that is gone, git runs no hook and says nothing.
* The hooks name the matching term in their refusal (the committer's own list); the workflows' scan never does, because its terms are a secret.
* The workflows' scan without the secret passes with a warning, so on a pull request from a fork it checks nothing; the release job uses `--required`.
* The workflows' `DENYLIST` secret is a copy of the denylist file: after a change the owner updates it by hand (an agent cannot set it); until then the scans use the old list.

## Avoid
* `--no-verify`, or any change to `core.hooksPath`, to get a commit through.
* A denylist term, or a path to the denylist, in a committed file or a commit message.

## Removed
`.githooks/` (`pre-commit`, `commit-msg`, `aft-common.sh`) and `.github/scripts/hooks-test.sh`: the Factory's hooks ([hooks](hooks.md)) replaced them.

## Quality
Not assessed.
