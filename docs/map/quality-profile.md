---
paths:
  - .github/workflows/check.yml
  - internal/nopython
  - review.toml
  - internal/gostyle
---
# The quality profile

## What it is
What matters most about the Factory's code, in the owner's order: **reliability, compatibility, maintainability, performance**. The one place an agent reads the quality rules and the check list before planning, writing or running tests. Principles sit beside the ranking ([principles](principles.md)).

* **Compatibility** means the tools work on Windows, Mac and Linux, and in Claude Code, PI and OpenCode.
* **Test levels** (`.github/workflows/check.yml`): `go test -race ./...` on Linux; the `platform` job, a matrix over `windows-latest` and `macos-latest` (one package list), for the placing and fetching packages, the package check and the pin judge (`internal/pkgcheck`, `internal/pin`), the launcher, the machine folders and the secrets lookup (`internal/machinedir`, `internal/secretfile`), the paid-key switch (`internal/modellogin`), `cmd/dev-pod`, the plan tools, the Linear client, the pages client, the quality tool, `model-use`, `pod-login` and the parts of dev-pod that differ by system (`internal/devpod/callerkey`, `session`, `target`, `newaccount`), the private-file writer (`internal/privatefile`), the CI box program (`internal/cibox`, `cmd/ci-box`) `internal/lease`, the landing job and its daemon (`internal/landing`, `internal/landing/queue`, `internal/landing/daemon`, `internal/landing/release`, `internal/landing/selfupdate`, `cmd/landing`), the sessions' side of `needs-you` (`internal/needsyou/local`), the program starter (`command`) and the job runner's process code (`internal/jobs`), `go-starts` (`cmd/go-starts`), the progress log (`internal/progresslog`, `cmd/progress`), the harness settings writer (`internal/harnesssettings`), the PM check (`internal/pmcheck`, `cmd/pm-check`), the Monitor (`cmd/monitor`, `internal/monitor/...`) and the pool client (`-race` on the Mac only); the no-Python gate (`internal/nopython`, owner, 15 December 2026: a tracked Python file is refused), run by every job; `govulncheck` for known vulnerabilities. **The `browser` job** draws the Monitor's page (`internal/monitor/window/page.html`) in Chromium and WebKit with `playwright-go`, in Microsoft's Playwright image (tag and library version pinned together; the image holds the browsers, a test never downloads), from the test-only module `browsertest/` and the JSON models the Monitor's own Go tests keep equal to the code's output. It runs only when the change touches the page, `internal/monitor/model/`, `browsertest/` or `check.yml` (the `scope` job decides, listing the changed files, and runs the tests when it cannot tell). A missing driver or browser fails the test; nothing skips.
* **The `check` workflow** runs, in the job `checks`, in order: `go vet ./...`, `go vet` of `browsertest/` (a module of its own, which `./...` skips), `go run ./internal/gostyle` (`gofmt -l`, failing and naming each file to format, then `staticcheck ./...` at the version `internal/gostyle` pins, failing on any finding; owner, 15 December 2026; then the program-start rule, which refuses any start of a program that does not go through the starter, [program starts](program-starts.md)), `go run ./internal/gostyle -root browsertest` (the same rules), `go test -race ./...`, `govulncheck`, the cross-compile, the change-file check (pull requests), `map-check check`, `map-check coupling --base origin/<base>` (pull requests), `sh .github/scripts/hooks-test.sh`, `sh .github/scripts/denylist-scan-test.sh`, a secret scan of the full history and a denylist scan of the full history. The last two are the ones a prose commit can fail. The required status `check` is the last job: it passes only when `checks` passed and the `browser` job passed or was out of scope on purpose (`scope` succeeded and said no); a skipped job in scope never counts. Beside them, `mac-window` builds the Mac `monitor` with cgo (`mac-build.yml`, as the release does) and `release-trial` builds the rest, checks that the manifest is refused without the Mac file, then writes it with that file and checks `monitor`'s files and Windows build kinds; it has no token and publishes nothing.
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
