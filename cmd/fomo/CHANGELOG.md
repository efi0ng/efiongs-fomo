# fomo changelog

## 0.3.4

- Built with the module's new requirements (age and terminal input, for `ci-box computer`); nothing in what it does changes.

## 0.3.3

With no pin beside it, `fomo` names the first-download script of the newest release, not the old one-line command.

## 0.3.2

No change in what it does: it imports packages that gained the Factory host file's place and reader (`machinedir.HostFiles`, `agentconf.ReadHost`).

## 0.3.1

No change in what it does: it imports packages whose names and settings moved with the rename of map-audit to map-caretaker.

## 0.3.0

The default folders are the Factory's own, under one machine folder (`efiongs-fomo` in the local app data folder on Windows, in the user config folder elsewhere); an older folder is used while it exists and the new one does not. Downloaded programs start afresh in the Factory's cache folder. `AFT_CACHE` and every path setting still win.

Settings and secrets lookup: the Factory's base secrets folder is read first, then the project's files (one lookup, `secretfile.Resolve`); an empty value is unset.

## 0.2.3

`fomo pin check` sends `GITHUB_TOKEN` with the release's `manifest.json` download too (Go drops it when GitHub redirects to its storage). A failed read is tried at most 3 times, never sooner than 5 seconds apart (5, then 10): after a network error or timeout, HTTP 5xx, a rate limit (waiting as GitHub says, and stopping at once past 2 minutes) or a release or manifest not yet found. Any other refusal stops at once. The reason names the request that failed and its real error; "has no published manifest.json" now means the release was read and has none. Each failed try, and at the end the requests made and the allowance left, are logged to standard error.

## 0.2.2

The child it starts goes through the Factory's command starter: from a terminal it is unchanged (same console, standard handles and Ctrl-C handler); started by a GUI git client, it opens no console window.

## 0.2.1

The suite's shared dependency list changed (the Monitor's window libraries were added), which gives every tool a new version number. What this tool does has not changed.

## 0.2.0

`fomo pin check --repo R --pr N --sha S` is the purity check of a pin pull request in `efiongs-fomo-agents`, ported from its `pincheck.py` with the same reasons and exit codes (0 `pincheck: pure pin`; 1 `pincheck: not pure: <reason>`, errors included). `fomo pin --change-dir DIR --message FILE` also writes the pin's change file (`DIR/pin-suite-<suite>.md`) and its commit message, the text the check accepts, from the same code; `fomo pin release-bot` prints the release bot's login. Plain `fomo pin <tag>|latest` is unchanged: it writes the pin alone and prints the same lines.

## 0.1.2

Rebuilt only: the module's `go.mod` and `go.sum` gained `modernc.org/sqlite` for `model-use`, and both are part of every tool's source hash. Nothing changes in this tool.

## 0.1.1

`fomo --version` ends with the suite the binary was built from, `(efiongs-fomo <tag>)`, as every tool's does; the pinned suite, when a pin is beside it, comes before as `, pinned suite <tag>`. The first release with `fomo` failed to publish because the line lacked it.

## 0.1.0

New tool: the Factory's launcher. `fomo <tool> [args...]` runs the tool the project's pin names (the package's tools manifest in the `.fomo/` beside the executable, never the current folder's), downloading its binary on first use, checking its sha256 on every use and caching it per user (`AFT_CACHE`, else `%LOCALAPPDATA%\efiongs-fomo` on Windows, `~/.cache/efiongs-fomo` elsewhere). Arguments pass on unchanged. On Mac and Linux `fomo` is replaced by the tool; on Windows it ignores Ctrl-C and Ctrl-Break while the tool runs and returns its exit code. `fomo pin [--manifest FILE] latest|<tag>` rewrites a pin from a release's manifest and prints what moved, a MAJOR move marked. `fomo --version` prints the launcher's version and the pinned suite. Exit 2 for no binary for the machine, a bad sha256, a failed download or an unreadable pin. A program with no `.fomo` beside it (the one just downloaded into a fresh clone) uses the newest suite's manifest to run `fomo-agents` only; any other tool exits 2, saying to run `fomo fomo-agents install`.
