---
paths:
  - cmd/release
  - release.toml
  - internal/sourcehash
  - internal/manifest
  - .github/workflows/release.yml
  - internal/firstdownload
---
# Release and change files

## What it is
How a merge to `main` becomes a release of the whole suite, and how a pull request is made to ask for one.

* A change file is `changes/<tool>/<name>.md`: the first line `MAJOR`, `MINOR` or `PATCH`, then the notes for whoever installs the tool. A pull request that changes a tool's source, or a package it imports, adds one for each such tool (`CONTRIBUTING.md`).
* `cmd/release check` (`go run ./cmd/release check --base REF`, run by the `check` workflow on pull requests; the suite's `kind = "tools"` rule): hashes each tool's source at the merge base and at `HEAD` and names every tool whose hash differs, or that is new, with no change file added by the branch. It prints `changecheck: <problem>` lines and exits 1 on problems, 2 when it cannot run.
* `internal/sourcehash`: the one source hash, used by the change check and the release manifest. It covers the tool's main package and every package of this module it imports (`go list -deps`): `.go` files except tests, files a build constraint leaves out, cgo, C, header, assembly and embedded files, minus every `version.go` and `CHANGELOG.md`. `go.mod` and `go.sum` are hashed too, so a dependency change moves every tool's hash; the toolchain is not.
* `cmd/release` (`prepare`, `build`, `manifest`; run by `release.yml`; its rule is the repository's `release.toml`): `prepare` raises each tool with change files by the largest bump, writes its `version.go` and `CHANGELOG.md`, deletes the change files and writes the commit and tag messages; the tag is `v0.YYYYMMDD.N`, N one more than the day's highest, from 0. `build` compiles every tool for `windows-amd64`, `linux-amd64` and `darwin-arm64` (`CGO_ENABLED=0`, `-trimpath`), except the Mac `monitor`, whose window needs cgo: `build --mac` makes only that, and only on a Mac. On Windows `monitor` is built as a window program. `manifest` prints `manifest.json`, and writes nothing and names the file when any tool's binary is missing. `build` and `manifest` are the `tools` rule's only: on the `package` rule they refuse.
* `release.toml` (`kind = "tools"` or `"package"`): the rule is per repository, so `efiongs-fomo-agents` runs the same tool. The package rule's `prepare` raises the highest `vX.Y.Z` tag (by number) by the largest bump, puts the changelog section on top of `CHANGELOG.md`, refuses a version already in it and reads CRLF but writes LF. Flags and exit codes: `cmd/release/README.md`.
* `internal/manifest`: the shape of `manifest.json` (suite tag; for each tool its version, source hash and each platform's file name and sha256). `dev-pod` reads it to check the `fomo-agents` it puts on a pod ([dev-pod](dev-pod.md)).
* **First-download scripts** (`internal/firstdownload`: `first-download.sh`, `first-download.ps1`): for a checkout with no launcher. The publish job copies them into `dist/` from the tag and publishes them under their own names beside `manifest.json`, which does not name them; their address is `releases/latest/download/<name>`. A caller saves the script to a file and runs it, so a failed download fails the caller, with the checkout's folder as an optional argument (needed where there is no `.git`). Each fetches the newest suite's `fomo`, refuses it unless its sha256 is the manifest's, and runs `fomo fomo-agents install`. `trial.yml` copies them the same way. A release without them publishes nothing, so a tag from before them cannot be published by hand.
* `release.yml`: on a push to `main` with change files, the release job (as the release App) runs `prepare`, scans the commit and tag for secrets and denylist terms and pushes commit and tag together; the `mac` job (`mac-build.yml`, a Mac runner) builds the Mac `monitor` with cgo from the tag and checks it reports the tag; the publish job runs only when it succeeded, builds from the tag, checks every Linux binary reports the tag as its suite version, builds a second time and warns on a difference (the Mac `monitor` is added after that check, since a Linux runner cannot make it), scans the binaries and the first-download scripts, makes the manifest and publishes the GitHub Release with the tag's message as notes, then sends one `repository_dispatch` (`suite-released`, the tag) to `efiongs-fomo-agents`, whose pin workflow moves the tools pin ([map launcher](https://github.com/efi0ng/efiongs-fomo-agents/blob/main/docs/map/map-launcher.md)); the dispatch has its own App token for that repository only and changes nothing in the Release. Run by hand with a tag, it only publishes that existing tag (with its Mac build) and sends no dispatch; a tag whose `cmd/release` has no `--mac` fails in the `mac` job and publishes nothing: a hand-published tag is pinned by a hand run of `efiongs-fomo-agents`' pin workflow.

## Runs on
GitHub Actions (`ubuntu-latest`); the Go code also runs locally.

## Used by
Every tool's source change; [commit-hooks](commit-hooks.md) supplies the denylist scan the release job runs. Tools read their own version from `version.go` and print the suite version from build info (`<tool> --version`).

## Touches
`cmd/<tool>/version.go` and `CHANGELOG.md`, `changes/`, git tags, the GitHub Release, the release App's key, the `DENYLIST` secret.

## Gotchas
* A change to a package several tools import changes each of their hashes, so every one needs a change file; so does a dependency change (`go.mod`, `go.sum`): one for every tool in the module.
* `version.go` and `CHANGELOG.md` are not part of a tool's source: do not edit them by hand, the release does.
* The release job pushes as its own App, not as `GITHUB_TOKEN`: a ruleset cannot name `GITHUB_TOKEN` as a bypass actor, and the App is the `main` ruleset's only bypass (`release.yml`).
* A release is never made twice: an existing tag, a version already in a changelog or a Release that exists is refused. If the build or publish fails after the tag is pushed, `gh workflow run release.yml -f tag=<tag>` publishes that tag.
* The publish job checks that every binary's `--version` line ends `(efiongs-fomo <tag>)` (the module version of the build); a new tool without that line fails the publish after its tag is pushed, so the tag has no Release (v0.20261215.0: `fomo` and `plan`).
* The release commit and tag are pushed together with `--atomic`; if `main` moved, both are refused and the change files stay for the next run.
* The release commit's own push runs the workflow again and finds no change files, so it makes nothing.
* The build runs in a clean checkout of the tag with its output outside it, so build info carries the tag rather than "modified".
* A failed dispatch shows only as a red run (the Release stays published); run the pin workflow by hand in `efiongs-fomo-agents` with the tag to recover it. A pin that stops after the dispatch opens one issue in `efiongs-fomo-agents` for that tag, not a failure here.
* `gh release create --notes-from-tag` cannot be combined with `--repo`; the workflow passes the notes as a file.
* A change file for a name that is not a folder under `cmd/` refuses the release.
* A new tool needs `cmd/<tool>/version.go`, a `CHANGELOG.md` holding only its title, and a `--version` line ending `(efiongs-fomo <tag>)`; `release` has all three.
* A tool that reads a project's `factory.toml` reads only its own table (and the top-level keys it needs) and ignores the rest; it refuses an unknown key only inside its own table, so a new tool adds its table with no change to the others. Every reader does so today: `[plan]` (`internal/planconf`), `[landing]`, `[daemon]`, `[quality]`, `[agents]`, `[account]` (FOMO-226).
* A hand-run `release.yml` for a tag from before `cmd/release` existed checks out code without it, so its build fails.

## Avoid
* A session writing or tagging a release: only `release.yml` does.
* A `factory.toml` reader that decodes the whole file strictly (`internal/tomlstrict`, or every `Undecoded` key refused): it would refuse every other tool's table.
* A project value (team key, label, bot name) built into a tool, or a setting read at import: read the file where the value is used.
* A card path of `changes/`: change files come and go with every pull request ([map-check](map-check.md)).

## Removed
None known.

## Quality
* **Invariants:**
  * Every `release` command refuses and writes nothing without a readable `release.toml` of a known kind (FOMO-110).
