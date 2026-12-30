---
paths:
  - .github/scripts
  - factory.toml
---
# Commit hooks and the denylist

## What it is
The checks that keep secrets and private terms out of this public repository: the Factory's hooks ([hooks](hooks.md)) at commit and push, and the workflows' scans.

* `factory.toml` `[hooks]` turns on `private_terms` and `noreply_identity` beside the secret scan, with no steps of its own.
* `.github/scripts/denylist-scan.sh [--required] FILE...`: the workflows' scan. It reads the terms from the `DENYLIST` environment variable (a repository secret) and fails naming only the file, never the term or the line. Without the secret it warns and skips, unless `--required`.
* `.github/scripts/denylist-scan-test.sh`: the `check` workflow's denylist scan test.
* `.github/scripts/install-gitleaks.sh`: installs gitleaks.

## Runs on
The hooks in [clones with hooks enabled](hooks.md); the scripts on GitHub runners (`ubuntu-latest`).

## Used by
Every commit and push in such a clone; the [`check` workflow](quality-profile.md) and the [release workflow](release.md).

## Touches
The denylist file, outside the repository: its path comes from `git config aft.denylist` or `AFT_DENYLIST`, with no fallback in the hook itself. The terms are one per line, case-insensitive plain text, `#` starts a comment.

## Gotchas
* See [Commit checks](../../README.md#commit-checks) to turn the hooks on. Where `core.hooksPath` names a folder that is gone, git runs no hook and says nothing [off-repo].
* The hooks name the matching term in their refusal (the committer's own list); the workflows' scan never does, because its terms are a secret.
* The release job uses `--required`.
* The workflows' `DENYLIST` secret is a copy of the denylist file: after a change the owner updates it by hand (an agent cannot set it); until then the scans use the old list [off-repo].

## Avoid
* `--no-verify`, or any change to `core.hooksPath`, to get a commit through.
* A denylist term, or a path to the denylist, in a committed file or a commit message.

## Removed
`.githooks/` (`pre-commit`, `commit-msg`, `aft-common.sh`) and `.github/scripts/hooks-test.sh`: the Factory's hooks ([hooks](hooks.md)) replaced them.

## Quality
Not assessed.
