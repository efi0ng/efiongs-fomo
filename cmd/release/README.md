# release

Makes a release of a repository and checks that a pull request asks for one. The suite's `check` and `release` workflows run it, and so do `efiongs-fomo-agents`'.

```
release prepare --date YYYYMMDD --message FILE --tag-message FILE
release check --base REF
release build --dist DIR [--mac]
release manifest --suite TAG --dist DIR
release --version
```

## The rule: `release.toml`

A repository commits its rule at its root. With no readable `release.toml` (missing, not TOML, an unknown key or kind), every command exits 2 saying so and writes nothing: never one repository's rule for the other, which could tag the package `v0.<date>.N` and skew every later version.

```toml
kind = "tools"                    # the suite: each tool under cmd/ has its own version

kind = "package"                  # a package released as one version
paths = ["skills/", "agents/", "docs/templates/", "package.json"]   # "/" ends a folder prefix; any other entry is one file
```

* **`tools`**: change files are `changes/<tool>/<name>.md`; `check` hashes each tool's source (`internal/sourcehash`) at the merge base and at `HEAD` and names every tool that differs, or is new, with no change file added by the branch. `prepare` raises each tool with change files by the largest bump, writes its `version.go` and `CHANGELOG.md`, deletes the change files and prints the tag `v0.YYYYMMDD.N` (N one more than the day's highest, from 0). `build` and `manifest` are this rule's only.
* **`package`**: change files are `changes/<name>.md`; `check` asks for one when a changed file is under `paths`. `prepare` raises the highest `vX.Y.Z` tag (by number: `v0.10.0` is above `v0.9.0`) by the largest bump, puts the notes on top of `CHANGELOG.md` and prints the tag `vX.Y.Z`; the tag message is the tag, a blank line and the notes.

A change file's first line is `MAJOR`, `MINOR` or `PATCH`, then the notes. `prepare` refuses, writing nothing, with no change file, a bad first line, no notes, a version already in the changelog, or an existing tag. It reads CRLF and writes LF.

## Exit codes

`check`: 0 with `changecheck: 0 problem(s)`; 1 with one `changecheck: <problem>` line for each problem and `changecheck: N problem(s)`; 2 when it could not run. The other commands: 0 done, 1 a refusal, 2 a wrong command line or no readable `release.toml`.
