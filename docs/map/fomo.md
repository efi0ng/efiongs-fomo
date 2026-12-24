---
paths:
  - cmd/fomo
  - internal/launcher
  - internal/pin
  - internal/startproc
---
# fomo

## What it is
The Factory's launcher, one Go program with no Python: `fomo <tool> [args...]` runs the tool the project's pin names, and `fomo pin` moves the pin. A project has it as `.fomo-bin/fomo` (`fomo.exe` on Windows), placed by `fomo-agents install` ([fomo-agents](fomo-agents.md)); the optional PATH install is not built (FOMO-108). A session runs the Factory's tools only through the pinned launcher and never downloads another copy.

* `fomo <tool> [args...]` (`cmd/fomo`): reads the pin, takes the tool's binary for this machine from the per-user cache (`AFT_CACHE`, else `suites` in the Factory's cache folder: `cache\suites` in the base folder on Windows, `~/Library/Caches/efiongs-fomo/suites` on a Mac, `efiongs-fomo/suites` in `$XDG_CACHE_HOME` or `~/.cache` elsewhere; [factory folders](factory-folders.md)), downloads it from the suite's release when it is missing, checks its sha256 against the pin on every use, then starts it with the arguments unchanged (`internal/launcher`).
* The pin is the package's tools manifest, `.fomo/skills/efiongs-fomo-map/scripts/tools-manifest.json`, in the `.fomo/` beside the executable's folder (`<exe dir>/../.fomo/...`), never the current folder's: it works from a worktree or a clone with no `.fomo/`.
* `fomo pin [--manifest FILE] [--change-dir DIR] [--message FILE] latest|<tag>`: rewrites the pin whole from that release's `manifest.json` (default file: the one beside the executable) and prints a line for the suite and one per tool, a MAJOR move marked. `--change-dir` and `--message` also write the pin's change file and commit message.
* `fomo pin check --repo R --pr N --sha S` (`internal/pin`): the purity check of a pin pull request in `efiongs-fomo-agents`. Exit 0 prints `pincheck: pure pin`; exit 1 prints `pincheck: not pure: <reason>`, and anything it cannot read counts as not pure, the reason naming the request that failed and its error ("has no published manifest.json" only for a release read with none). `GITHUB_TOKEN` goes with every request, the manifest download included. A failed read is tried at most 3 times, never sooner than 5 seconds apart (5, then 10): a network error or timeout, HTTP 5xx, a rate limit (the wait GitHub names; past 2 minutes it stops with no further request) and a release or manifest not found; any other refusal stops at once. Each failed try (status, GitHub's message, rate-limit headers, request id, the wait) and the requests made with the allowance left go to stderr: the workflow takes stdout as the reason (FOMO-285). `fomo pin release-bot` prints the release bot's login.
* `fomo --version`: the launcher's version, the pinned suite when a pin is there, and last the suite it was built from (`(efiongs-fomo <tag>)`), which the release job checks of every tool.
* Starting (`internal/startproc`): on Mac and Linux `fomo` replaces itself with the tool (`syscall.Exec`: same process id, the harness gets the signals, the status is the tool's). On Windows it runs the tool as a child through the [starter](program-starts.md) (hidden only when `fomo` has no console itself), ignores Ctrl-C, Ctrl-Break and console close while it runs, and returns its status; with no console to set the handler on (a credential helper started by a GUI git client or a remote shell) it runs the tool anyway. `fomo-agents run` starts a harness the same way.
* A program with no `.fomo/` beside it, which is how the first-download line of the package's joining guide starts a fresh clone, takes the newest suite's manifest (a note on stderr) for `fomo-agents` only: any other tool exits 2 and says to run `fomo fomo-agents install`. A pin that is there but unreadable is refused.
* Exit 2 for every refusal: no binary for this machine, a sha256 that is not the pin's (nothing is kept or run), a failed download, no such tool in the suite (`launcher.Missing`, as is no binary for the platform: the daemon's self-update takes it as a refusal, not a fault to retry), an unreadable pin, a wrong command line.

## Runs on
Windows, Mac and Linux. The check workflow runs its tests on all three (Linux with `-race`, Mac with `-race`, Windows plain).

## Used by
Every project's sessions and scripts (`fomo plan ...`, `fomo map-check ...`, `fomo fomo-agents ...`, `fomo linear ...`, `fomo pages ...`); the package's pin workflow (`fomo pin`); the plan tools' git credential helper (`.fomo-bin/fomo plan credential`).

## Touches
The release assets on GitHub (read only), the per-user cache, and the pin file for `pin`. It writes no project file otherwise; placing `.fomo-bin/fomo` is `fomo-agents`'s.

## Gotchas
* The launcher is not in `.fomo/`: on Windows a folder holding a running program cannot be renamed, and `install` swaps `.fomo/` by renaming it.
* The package's Python `tools.py` (efiongs-fomo-agents) stays for the landing's callers and as the fallback of checkouts that have no `.fomo-bin/fomo` yet; every caller this plan moved uses `fomo`.
* The cache check reads the whole file on every use: a binary swapped in the cache is replaced by a fresh download, never run.
* Windows cannot replace a cached binary that is running: that is fine when the file there already has the pinned sha256.
* `pin check` once read the release with no token and dropped every error, so a rate limit read "has no published manifest.json" (FOMO-150, FOMO-193, FOMO-285); Go's client drops the token itself when the asset redirects to GitHub's storage.

## Avoid
* Reading the pin from the current folder: a worktree or a fresh clone has none.
* Running a binary whose sha256 was not checked in this run, or a download kept before its check.
* Project names or paths in the code: a project's facts come from its own pin and files.
* Logging the token, or a redirected asset address: its query is signed, and Go's errors carry it (`pin check` logs `networkError`'s text, never the address).

## Removed
The cache root `efiongs-fomo` (binaries directly in it): they are now in `suites` below the cache folder and fetched again once; the old folder is left in place.

## Quality
* **What matters most:** a tool that runs is the one the pin names, checked on every use; an interrupt is the tool's, never the launcher's.
* **Invariants:**
  * The change file and message `fomo pin` writes are what `fomo pin check` accepts: one package, `internal/pin` (FOMO-110).
