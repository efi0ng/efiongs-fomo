---
paths:
  - .githooks
  - .github/scripts
---
# Commit hooks and the denylist

## What it is
The checks that keep secrets and private terms out of a public repository, locally at commit time and in the workflows.

These are this repository's own hooks. The hooks the Factory places in any project's clone are on [hooks](hooks.md).

* `.githooks/pre-commit`: refuses a commit when the author or committer identity is not a `users.noreply.github.com` address or holds a denylist term, when `gitleaks` finds a secret in the staged changes (or is not installed), or when a staged file's name or content holds a denylist term.
* `.githooks/commit-msg`: refuses a message (comment lines left out) that holds a denylist term.
* `.githooks/aft-common.sh`: sourced by both; loads the denylist and matches terms.
* `.github/scripts/denylist-scan.sh [--required] FILE...`: the workflows' scan. It reads the terms from the `DENYLIST` environment variable (a repository secret) and fails naming only the file, never the term or the line. Without the secret it warns and skips, unless `--required`.
* `.github/scripts/hooks-test.sh` and `denylist-scan-test.sh`: try the hooks and the scan in a throwaway repository with a made-up denylist; each refusal must give its own message, so a refusal for the wrong reason fails. The `check` workflow runs both.
* `.github/scripts/install-gitleaks.sh`: installs the `GITLEAKS_VERSION` Linux build into `/usr/local/bin` after checking the archive against the release's checksums.

## Runs on
The hooks on any machine with POSIX `sh` (Git for Windows included) and `gitleaks` on the path; the scripts on the GitHub runners (`ubuntu-latest`).

## Used by
Every commit in a checkout with `core.hooksPath` set to `.githooks`; the `check` workflow (full-history secret and denylist scans, the two tests) and the release job's scan of the release commit, tag and binaries ([release](release.md)).

## Touches
The denylist file, outside the repository: its path comes from `git config aft.denylist` or `AFT_DENYLIST`, never from a committed default. The terms are one per line, case-insensitive plain text, `#` starts a comment.

## Gotchas
* A hook with no denylist, an unreadable one or one with no terms refuses the commit; it never skips.
* The local hooks name the matching term in their refusal (the committer's own list); the workflows' scan never does, because its terms are a secret.
* The workflows' scan without the secret passes with a warning, so on a pull request from a fork it checks nothing; the release job uses `--required`.
* The workflows' `DENYLIST` secret is a copy of the denylist file: after a change the owner updates it by hand (an agent cannot set it); until then the scans use the old list.
* `hooks-test.sh` builds its fake secret at run time so that this file itself passes the secret scan. It does not cover the missing-`gitleaks` branch.

## Avoid
* `--no-verify`, or any change to `core.hooksPath`, to get a commit through.
* A denylist term, or a path to the denylist, in a committed file or a commit message.

## Removed
None known.

## Quality
Not assessed.
