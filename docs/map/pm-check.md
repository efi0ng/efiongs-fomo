---
paths:
  - cmd/pm-check
  - internal/pmcheck
  - internal/fmplace
---
# pm-check

## What it is
The PM's check as one read-only command, `fomo pm-check`, with no options but `--help` and `--version`: it reads what a PM watches and prints only the lines the PM acts on (`cmd/pm-check` is the shell; `internal/pmcheck` the settings and the reading, one file for each part).

* Settings (`settings.go`): `~/.config/efiongs-fomo/pm/pm.toml` in the user's home folder on every system: `products`, `login_from`, and optional `needs_you`; `page.md` and `notes.md` sit beside it. That folder, from `internal/fmplace` (one function for the check and `fomo-agents fm`), is the Floor manager's place: its session starts there (`fomo-agents fm claude`, [fomo-agents](fomo-agents.md)), so the check, `page.md` and `notes.md` are read from the session's own folder. An unknown or missing key, a relative path or a missing file is a `SettingsError`: reason, full path and an example on stderr, exit 2, no part. Each product's `factory.toml` is read only for `linear_team`, `linear_label`, `[plan] base` and a `[dev_pod]` table; `owner/name` comes from `git remote get-url origin` (`product.go`).
* Parts, read at the same time and printed in order (`check.go`): sessions, needs you, pods, branch, pull requests, Linear lists, page sizes. A part with no lines leaves no heading, and a part that could not be read is its heading and one `FAILED: <program>: <reason>` line (200 characters), so a missing part always means it was read and is empty. Nothing printed at all says `nothing to report`.
* Outside programs go through one `Runner` (`runner.go`): stdout and stderr apart, a time limit for each and `cmd.WaitDelay`, so a child that still holds the output cannot hang the check. Its stderr is only ever a source of a `FAILED` reason: its first `fatal:` or `error:` line, else its last line (git follows its reason with advice whose last line says nothing; FOMO-237). Linear is read in process with `internal/linear` (`Client.List`, `OpenOnly`, `AllPages`), one client and its lists one after the other, with `login_from`'s `.env` as the login source unless the environment has one.
* The branch part lists a workflow whose newest finished run on the default branch failed, from the newest 100 runs (`runWindow`; the branch gets 12 to 32 runs a day of all workflows) told by workflow name: a red `Full check` (the daily full run, [quality profile](quality-profile.md)) stays a line until a later full run passes, whatever `Check` runs follow it.
* Exit 0 whenever the check ran, failed parts included: a caller looks for `FAILED`.

## Runs on
Windows, Mac and Linux, on the PM's computer: `hc`, `gh` and `git` on the path, and `.fomo-bin/fomo` in `login_from` (for `needs-you list`) and in each product with a `[dev_pod]` table (for `dev-pod list`). The `platform` job runs its tests on Windows and Mac.

## Used by
The PM skill of the workflow package, once it names the command.

## Touches
`~/.config/efiongs-fomo/pm/` (reads only), each product's `factory.toml` and git, GitHub through `gh`, Linear's API, Herdr through `hc`. `git fetch` moves `origin/*`, and `dev-pod list` makes Herdr forget the machines of pods that are gone: the only changes outside this process.

## Gotchas
* `needs_you` (the Needs you list) and `dev-pod list` run through the checkout's launcher, not a program on the path; on Windows the launcher may be `fomo.exe`.
* The programs run without `HC_TERMINAL_ID` (the caller's terminal is read from the check's own environment) and with `GIT_TERMINAL_PROMPT=0`.
* A pull request's tests are read from both kinds of entry GitHub gives: a check run (`name`, `status`, `conclusion`) and a commit status (`context`, `state`); of several runs of one check on the head the newest counts, and an entry with no start time is the newest.
* `internal/needsyou` is not imported: a change there would need a change file for this tool too, so the few words read from its reply are copied (`needsyou.go`).
* `needs-you list` gets 20 s, not 10 s: the needs-you command waits up to 15 s for its service before it falls back to its kept list, so a shorter limit would never show the kept list of an offline service.
* A space is the text before the first `/` of a terminal's `where`, trimmed (`dev/home` and `dev / home` are both in `dev`). A caller's terminal that is not in `hc ls` is one `FAILED` line; the `pm=steer` sessions of other spaces (label read with `hc get`) and the machines still print.
* Every printed line has its whitespace, newlines included, folded to single spaces where the parts are rendered (`oneLine`), since titles and reasons come from outside. Only a `[dev_pod]` table enables pods (`dev_pod = false` does not), `needs_you = ""` is refused, and a Needs you reply without `sources` is `FAILED`.
* A commit status is its own entry beside a check run of the same name.
* The session in the place signs its own Linear writes as agent-one from the place's `.env`; a command for a product runs from that product's checkout with the checkout's own launcher (a subshell or a tab there), so it is agent-eva: `progress` and `dev-pod` take their identity only from the folder they run in (no folder option), `plan` finds its checkout from the current folder (the place is no git folder), and the place's launcher runs the Factory's range, not the product's pin. A plain `cd` into a checkout persists in Claude Code and would sign a later Linear write as agent-eva, so the session runs a product command in one call that keeps its folder.
* `git log` ends with `--` so an unknown branch is one error line, not git's usage hint.

## Avoid
* A team, label, space, repository or path of any project in the code, tests or README: they come from the settings and each product's files.
* Anything on stdout but the parts, or anything on stderr unless the exit is 2.
* A write to the library or a call that steers a session (`hc send`, `label`, `close`): the check only reads.
* Changing `internal/linear` for this tool.

## Removed
None known.

## Quality
* **What matters most:** reliability: a failure is never an empty part.
* **Invariants:**
  * An unreadable part prints `FAILED: <reason>`; the others still print; after a failed fetch the last known commits print under the `FAILED` line; an offline Needs you list prints `FAILED` above its last lines.
  * A pull request's tests never read as passed while one runs or has failed.
  * Each program has a time limit and `WaitDelay`.
* **Evidence a change needs:** in-process tests with a stub runner and the Linear stand-in server (no real Linear, no login value printed); the time-limit test starts a real child process.
