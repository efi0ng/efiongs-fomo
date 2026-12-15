# fomo

The Factory's launcher. `fomo <tool> [args...]` runs the tool of the suite a project pins, downloading its binary on first use and checking its sha256 on every use. No Python.

```
fomo <tool> [args...]
fomo pin [--manifest FILE] latest|<tag>
fomo --version
```

A project has it as `.fomo-bin/fomo` (`fomo.exe` on Windows), placed by `fomo-agents install`. The pin is the package's tools manifest in the `.fomo/` beside that folder (`<executable folder>/../.fomo/skills/efiongs-fomo-map/scripts/tools-manifest.json`), never the current folder's, so `fomo` works from a worktree that has no `.fomo/`.

* Binaries are cached per user: `AFT_CACHE`, else `%LOCALAPPDATA%\efiongs-fomo` on Windows, else `~/.cache/efiongs-fomo`, one folder per suite. A cached file whose sha256 is not the pin's is downloaded again; a download whose sha256 is not the pin's is refused and not kept.
* Arguments pass on unchanged. On Mac and Linux `fomo` is replaced by the tool (same process id, the tool gets the signals and its status is the status). On Windows it ignores Ctrl-C, Ctrl-Break and a closing console while the tool runs, and returns the tool's exit code.
* `fomo pin` rewrites the pin whole from a release's `manifest.json` and prints one line for the suite and one per tool, a MAJOR move marked. `--manifest` names another file (the package's pin workflow, which runs it in a checkout of the package).
* A `fomo` with no `.fomo/` beside it (the one a fresh clone just downloaded) uses the newest suite's manifest for `fomo-agents` only (any other tool exits 2, saying to run `fomo fomo-agents install`); `fomo fomo-agents install` then places `.fomo/` and `.fomo-bin/fomo`.
* Exit 2: no binary for the machine, a sha256 that is not the pin's, a failed download, an unknown tool, an unreadable pin, a wrong command line.

## A fresh clone

The package's joining guide has one line for `sh` and one for PowerShell that fetch the newest suite's `fomo`, check it against that release's `manifest.json` and run `fomo fomo-agents install`.
