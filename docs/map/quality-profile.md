---
paths:
  - .github/workflows/check.yml
  - .github/workflows/check-jobs.yml
  - .github/workflows/full.yml
  - .github/test-exclusions.txt
  - internal/testplan
  - .github/actions
  - .github/scripts/scope.sh
  - internal/nopython
  - review.toml
  - internal/gostyle
---
# The quality profile

## What it is
What matters most about the Factory's code, in the owner's order: **reliability, compatibility, maintainability, performance**. The one place an agent reads the quality rules and the check list before planning, writing or running tests. Principles sit beside the ranking ([principles](principles.md)).

* **Compatibility** means the tools work on Windows, Mac and Linux, and in Claude Code and OpenCode.
* **Test levels** (`.github/workflows/check-jobs.yml`): `go test -race ./...` on Linux; the `platform` job, a matrix over `windows-latest` and `macos-latest`, which tests every package except that system's entries of the exclusion file (`go run ./internal/testplan packages`; `-race` on the Mac only), so the placing and fetching packages, the launcher, the plan tools, the Monitor, the parts of dev-pod that differ by system and the rest are all there; the no-Python gate (`internal/nopython`, owner, 15 December 2026: a tracked Python file is refused), run by every job; `govulncheck` for known vulnerabilities. **The `browser` job** draws the Monitor's page (`internal/monitor/window/page.html`) in Chromium and WebKit with `playwright-go`, in Microsoft's Playwright image (tag and library version pinned together; the image holds the browsers, a test never downloads), from the test-only module `browsertest/` and the JSON models the Monitor's own Go tests keep equal to the code's output. It runs only when the change touches the page, `internal/monitor/model/`, `browsertest/`, `check.yml` or `check-jobs.yml` (the `scope` job decides, listing the changed files, and runs the tests when it cannot tell). A missing driver or browser fails the test; nothing skips.
* **The `check` workflow** (`check.yml`) calls `check-jobs.yml`, the one definition of the jobs (a later run, such as a scheduled full one, calls the same file), and ends with the required status `check`. The jobs run in parallel: `gates` (fails within about a minute: the change-file check (pull requests), `map-check check`, `map-check coupling --base origin/<base>` (pull requests), `go test ./internal/nopython` (reads the whole checkout, so never scoped), `sh .github/scripts/hooks-test.sh`, `sh .github/scripts/denylist-scan-test.sh`, a secret scan of the full history and a denylist scan of the full history; the last two are the ones a prose commit can fail; its checkout is `fetch-depth: 0`, since on a shallow one the scans read one commit and pass); `lint` (`go vet ./...`, `go vet` of `browsertest/` (a module of its own, which `./...` skips), `go run ./internal/gostyle` (`gofmt -l`, failing and naming each file to format, then `staticcheck ./...` at the version `internal/gostyle` pins, failing on any finding; owner, 15 December 2026; then the program-start rule, [program starts](program-starts.md)) and the same for `browsertest`); `race test` (`go test -race ./...`); `build` (`govulncheck`, then the cross-compile). Beside them, `platform` (Windows, and the Mac when `scope` says so), `mac-window` (builds the Mac `monitor` with cgo, `mac-build.yml`, as the release does, on every pull request) and `release-trial` (builds the rest, checks that the manifest is refused without the Mac file, then writes it with that file and checks `monitor`'s files and Windows build kinds; no token, publishes nothing); the last two are not part of the verdict: they never held a merge. **Scoped tests** (owner, 2026-12-24): a pull request runs `go test ./...` on Linux (`-race`) and `testplan packages` on Windows and Mac, and Go's own test cache runs only the packages whose code, imports or read files changed, and reuses the rest; a cache that cannot be restored runs everything. `scope` (`.github/scripts/scope.sh`, over the changed paths against the base, or the commit before on a push; yes to all when it cannot tell, and in a full run) outputs `browser`, `fresh` and the `platforms` matrix: the Mac is in the matrix only when a `_darwin` or `_unix` Go file (any `_<os>`/`_test` suffix after it), `mac-build.yml`, `go.mod`/`go.sum` or the check's workflow files changed (a file that is Mac-only by build tag alone is not seen; the daily run catches it); `fresh` (`-count=1` on all three systems) is set by a change to `check.yml`, `check-jobs.yml` or the Go cache actions (`full.yml` is a run of its own and not one of them); `go.mod` and `go.sum` re-run everything by themselves. A package whose test reads outside it (git, repo files, environment) re-runs when that input changes: about 18 packages re-ran in a run with no Go change (Linux 117 of 135 packages reused), and tests reading what Go does not track are left to the daily run. The `verdict` job sets the workflow's output `passed` to `yes` only when `gates`, `lint`, `race test`, `build`, `platform` (every matrix entry) and `scope` succeeded and the `browser` job succeeded or was out of scope on purpose (`scope` succeeded and said no); a skipped, cancelled or failed job in scope never counts, and `check` fails unless `passed` is `yes`. A push to `main` that changes only `version.go` and `CHANGELOG.md` files and `changes/` (what the release commit changes) runs no Check (`paths-ignore`); any other merge runs it, scoped by the commit before. Every job that builds (`lint`, `race test`, `build`, `platform`) keeps its own Go build and module cache (and staticcheck's, for `lint`): restored by prefix from the newest one saved, saved only by a push to `main` under a key of its own run (`.github/actions/go-cache-restore` and `go-cache-save`), so a pull request builds warm and never crowds `main`'s caches out of GitHub's 10 GB.
* **The `Full check` workflow** (`full.yml`, `internal/testplan`, `.github/test-exclusions.txt`; owner, 2026-12-24) calls `check-jobs.yml` with `full: true`: every job whole, the browser job never skipped, `go test -race -count=1 ./...` on Linux and `go test -count=1` (with `-race` on the Mac) of every package on Windows and Mac, never a cached result. It runs once a day at 03:17 UTC on `main`, by hand (`workflow_dispatch`), and on a pull request that changes `full.yml` or the exclusion file. It only restores the Go caches (the save step runs on a `push` to `main` only), so a daily run adds nothing to the 10 GB. Its own job `fullverdict` also judges `mac-window` and `release-trial`, which `check`'s verdict leaves out, and the workflow's last job `passed` fails unless all passed. **The exclusion file** `.github/test-exclusions.txt` (`<windows|darwin> <package> FOMO-<n>`) lists the packages that fail on one system and are left out of that system's full run, each with the catalog issue that holds the failure; `go run ./internal/testplan packages` prints the module's packages minus the running system's entries (an entry naming no package is an error). It is a baseline set once, on the first full run on Windows and Mac: it only shrinks, nothing is added, and `check` (`go run ./internal/testplan check --base origin/<base>`, in `gates`) fails a pull request that adds an entry or deletes the file; a base without the file passes. A red full run reaches the PM through [pm-check](pm-check.md): its own workflow name keeps a green `check` run from hiding it.

* `plan submit` runs `internal/gostyle` before it pushes (`factory.toml`, `[[plan.submit]]`), so a session learns of a format, `staticcheck` or program-start fault before GitHub does. A `staticcheck` finding is fixed in the code; an ignore entry (a `//lint:ignore` line or a `staticcheck.conf`) needs the owner's word.
* **The review run at Shipping** (`docs/review-run.md`, settings `review.toml`, [review](review.md)): a branch that changes any code, whatever its size and deletions included, is reviewed on a leased pod by OpenCode with `gpt-6.2-sol` at medium thinking, capped at $2.00 for the model and $0.50 for the pod a run (the agreed caps; spend outside them is the owner's). A prose-only branch (`review needed --min-lines 1 --count-deleted` says `no` outside `docs/`, `*.md`, `changes/`, `images/`, `LICENSE`) gets the plan challenger in branch mode, which also runs where the pod review could not. A raise of a cap is a pull request the owner approves: the paid run uses the branch's own `review.toml` but refuses caps above those of `origin/main`'s file (and a dropped `[model_login]`); with no such file there nothing is compared.
* The owner approves each merge, except the kinds listed under Quality invariants. Card-format changes are the owner's ([the map skill's rule](https://github.com/efi0ng/efiongs-fomo-agents/blob/main/skills/efiongs-fomo-map/SKILL.md)).

## Runs on
GitHub Actions (`ubuntu-latest`, and `windows-latest` and `macos-latest` for the `platform` job).

## Used by
Every plan: refinement before proposing steps, executors before writing or running tests; the pull request's `check` is the gate.

## Touches
[Release](release.md) (the change-file check), [commit-hooks](commit-hooks.md) (the scans), [map-check](map-check.md) (the map and coupling steps), [program starts](program-starts.md) (`gostyle` runs its rule).

## Gotchas
* `coupling` needs the full history (`fetch-depth: 0`), never `--depth`, and reads `base_ref`, which a push to `main` lacks: it runs on pull requests only.
* A bad `Card-checked:` line fails the pull request's `check`; no commit hook judges it.
* `govulncheck` must be at least as new as the Go it scans, or the check job fails: keep it current.
* A Go test server listens on `127.0.0.1`, never on all interfaces: Windows Firewall asks an administrator once per test binary.

## Avoid
* Listing the checks again in `AGENTS.md`: it points here.
* Adding a line to `.github/test-exclusions.txt`: it loosens a check and is the owner's word; a fixed package is deleted from it instead.
* Pinning `staticcheck` anywhere but `internal/gostyle`: the workflow and `plan submit` both run that program.

## Removed
None known.

## Quality
* **What matters most:** it says what the owner ruled, unchanged, and is where the checks are listed once.
* **Invariants:**
  * The ranking, the principles and the owner-check list are the owner's; an agent changes them only from an owner ruling its plan records, and never reorders, adds to or loosens them on its own.
  * Every merge needs the owner's approval except the kinds listed here; today one, a pure pin PR in efiongs-fomo-agents ([what makes a pin pure](https://github.com/efi0ng/efiongs-fomo-agents/blob/main/docs/map/map-launcher.md)). Adding a kind is a pull request the owner approves.
  * A failing check is fixed, never silenced; skipping, silencing or loosening any check needs the owner first. Making a check stricter never needs the owner.
  * The `main` ruleset (a pull request, one approval of the last push, the check `check`, merge commits only, no force-push or delete; the release App its only bypass, on this repository only), push protection and secret scanning stay on.
* **Evidence a change needs:** the review run above for a branch that changes code, a diff review and `map-check check` and `coupling` with 0 problems; a change to `check.yml` is proved by its own pull request run.
* **Only the owner checks:** new or changed principles; silencing, skipping or loosening any check; spend outside agreed caps; every merge except the listed kinds; card-format changes.
