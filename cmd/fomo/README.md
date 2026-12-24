# fomo

The Factory's launcher. `fomo <tool> [args...]` runs the tool of the suite a project pins, downloading its binary on first use and checking its sha256 on every use. No Python.

```
fomo <tool> [args...]
fomo pin [--manifest FILE] [--change-dir DIR] [--message FILE] latest|<tag>
fomo pin check --repo R --pr N --sha S
fomo pin release-bot
fomo --version
```

A project has it as `.fomo-bin/fomo` (`fomo.exe` on Windows), placed by `fomo-agents install`. The pin is the package's tools manifest in the `.fomo/` beside that folder (`<executable folder>/../.fomo/skills/efiongs-fomo-map/scripts/tools-manifest.json`), never the current folder's, so `fomo` works from a worktree that has no `.fomo/`.

* Binaries are cached per user: `AFT_CACHE`, else `suites` in the Factory's cache folder (`%LOCALAPPDATA%\efiongs-fomo\cache\suites` on Windows, `~/Library/Caches/efiongs-fomo/suites` on a Mac, `efiongs-fomo/suites` in `$XDG_CACHE_HOME` or `~/.cache` on Linux), one folder per suite, never pruned. A cached file whose sha256 is not the pin's is downloaded again; a download whose sha256 is not the pin's is refused and not kept.
* Arguments pass on unchanged. On Mac and Linux `fomo` is replaced by the tool (same process id, the tool gets the signals and its status is the status). On Windows it ignores Ctrl-C, Ctrl-Break and a closing console while the tool runs, and returns the tool's exit code.
* `fomo pin` rewrites the pin whole from a release's `manifest.json` and prints one line for the suite and one per tool, a MAJOR move marked. `--manifest` names another file (the package's pin workflow, which runs it in a checkout of the package).
* `--change-dir DIR` also writes the pin's change file, `DIR/pin-suite-<suite>.md` (`MAJOR` when a tool moves a major version, else `PATCH`, a blank line, then the report lines), and `--message FILE` the pin commit's message (`Pin the tools at suite <suite>`, a blank line, `Card-checked: docs/map/map-launcher.md`). Without them `fomo pin` writes the pin alone.
* `fomo pin check` is the purity check of a pin pull request (`efiongs-fomo-agents`' automerge): it reads the pull request and the suite's release from GitHub's API (`GITHUB_TOKEN`, when set, for the API only, never for the release asset) and prints `pincheck: pure pin` (exit 0) or one `pincheck: not pure: <reason>` line (exit 1; anything it cannot read counts). A pure pin changes exactly the pin and `changes/pin-suite-<suite>.md`; the pin is byte for byte the `manifest.json` published with that release, made and uploaded by the release bot; the change file and every commit message are the text `fomo pin --change-dir --message` writes (one Go package, so writer and judge cannot disagree). `fomo pin release-bot` prints the release bot's login, which that workflow needs.
* A `fomo` with no `.fomo/` beside it (the one a fresh clone just downloaded) uses the newest suite's manifest for `fomo-agents` only (any other tool exits 2, saying to run `fomo fomo-agents install`); `fomo fomo-agents install` then places `.fomo/` and `.fomo-bin/fomo`.
* Exit 2: no binary for the machine, a sha256 that is not the pin's, a failed download, an unknown tool, an unreadable pin, a wrong command line.

## A fresh clone

The package's joining guide has one line for `sh` and one for PowerShell that fetch the newest suite's `fomo`, check it against that release's `manifest.json` and run `fomo fomo-agents install`.
