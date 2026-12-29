# Contributing

Turn the git hooks on in every clone before the first commit. Place the launcher first (see the README, "Commit checks"), then:

```
git config aft.denylist /path/to/denylist.txt
.fomo-bin/fomo hooks on
```

A clone that still has `core.hooksPath` set runs `git config --unset core.hooksPath` first.

Do not bypass them with `--no-verify`.

## A checkout's identity

A Factory checkout names its identity in its own `.env`, one line: `FOMO_IDENTITY=agent-eva`. The Factory's commands (the Linear client among them) then read `secrets.agent-eva.env` and `settings.agent-eva.env` from the Factory's secrets folder ([factory folders](docs/map/factory-folders.md)); without it they find no login. Git ignores `.env` (`.gitignore`), so it is never committed; a worktree `plan new` makes gets its own copy.

Changes go in through a pull request. It needs the check workflow green and one approval from the repository owner (the one exception is listed on the [quality profile](docs/map/quality-profile.md)); it is then merged with a merge commit.

## Change files

Each tool lives in `cmd/<tool>/`. A pull request that changes a tool's source, or the source of a package it imports, adds a file `changes/<tool>/<name>.md`: the first line is `MAJOR`, `MINOR` or `PATCH`, then the notes for whoever installs it. The check workflow (`go run ./cmd/release check --base REF`; the rule is `release.toml`) hashes each tool's source (`internal/sourcehash`) at the pull request's merge-base and at its head, and names every tool whose hash differs, or that is new, and has no file added by the pull request. A change to a package several tools import names all of them. Do not edit `cmd/<tool>/version.go` or `cmd/<tool>/CHANGELOG.md`: the release does (neither counts as a source change). A new tool starts with `const Version = "0.0.0"` and a `CHANGELOG.md` holding only its title.

## Releases

A merge to `main` that brings change files makes a release (`.github/workflows/release.yml`, logic in `cmd/release`, which `efiongs-fomo-agents` runs too under its own `release.toml`). It raises each tool by the largest bump among its change files, writes `version.go`, moves the notes into the tool's `CHANGELOG.md` under the new version, deletes the change files, and commits and tags `v0.YYYYMMDD.N` (UTC date; N counts that day's releases from 0). The commit and tag are scanned for secrets and denylist terms, then pushed to `main` together by the release App. From the tag it builds every tool for each platform (`CGO_ENABLED=0`, `-trimpath`) and publishes a GitHub Release with the binaries and `manifest.json`. An existing tag or version is never released again. If the build or publish fails after the tag is pushed, `gh workflow run release.yml -f tag=<tag>` publishes that tag; it refuses a tag that already has a Release.
