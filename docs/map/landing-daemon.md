---
paths:
  - internal/landing/daemon
  - internal/landing/queue
  - internal/landing/release
  - internal/landing/selfupdate
  - cmd/landing/daemon.go
  - cmd/landing/release.go
  - cmd/landing/update.go
  - cmd/landing/watch.go
---
# landing daemon

## What it is
The program that decides which pull request is tested next, settles merges, makes releases and updates itself, for any project that lands through the Factory. It is the `daemon`, `request-release` and `watch` commands of `cmd/landing`; the test it starts is [landing](landing.md)'s job. Nothing in the code, the tests or this card names a project: every fact is the project's `factory.toml` or the host's daemon file.

* The loop for one project (`internal/landing/daemon`, `Loop`: its folder, GitHub client, settings and job kind, no globals). One pass: collect a finished test (`slot.go`), settle merges, run the hooks, then update one branch or start one test (`loop.go`). The slot is kept across passes and restarts by what exists: the request file `landing.json`, the pending status naming the base and try, the job service's record; a start writes them in that order. A result is posted as its comment (once, by the trailer of its job), then its status, then its files go. A pending status with no request file (a replacement box) is recovered.
* Decisions (`internal/landing/queue`, plain functions on plain data): who may land (`approval.go`: the owner's newest decision on the current head; an approval GitHub kept across a push counts when its review decision says so), what is done next and when a failure is tried again (`queue.go`), the status and the comment a result gets (`result.go`, `comment.go`, `lines.go`), the pull request watch (`watch.go`). The loop says why a pull request is held back once for each owner decision, in the order the reasons were met: the ones that keep a pull request out of the queue (in the order GitHub listed them), then the queue's own.
* Merge settlement (`settle.go`): a merge of a plan branch of this repository with no landed comment of the landing bot gets its release asked for (newest first; a failed read stops the pass so an older merge is never released before a newer one), then the landed comment with the PR's total cost. A refused release is kept in `settling/<commit>.json` until its comment is posted.
* Releases (`internal/landing/release`): a project's `[[daemon.release]]` lines. A `landing` line makes its next tag after a landing that brought in one of its change files; a `request` line serves a `release-request` tag (the note on it goes to the log store before the tag is deleted). The release commit, the annotated tag and a merge commit are made by the landing bot: `Releaser.Name` and `Email` (from `[landing] bot_name` and `bot_email`) go as `-c user.name`/`user.email` on each git call that makes an object, so no release depends on the clone's or the machine's git identity, and a releaser without them refuses (an error naming the missing setting). The release commit is made on the chosen commit, merged into the target (fast-forward, else a merge commit) and the target and the tag are pushed together or not at all; GitHub's tags, never the note, decide whether a release exists. `touched_by` is RE2, anchored at the path's start, with no lookahead.
* Self-update (`internal/landing/selfupdate`): one update for the whole daemon, set as every loop's `Update` hook. It takes a newer tag of a project's `landing` release line that contains the commit of its release copy, then a newer Factory package; it waits until the job service runs no job. The look at a project's release tags comes first and holds nothing; the loop's `Holding` hook holds new tests and branch updates only once that look has found a newer tag and while this daemon's own job kinds are the only jobs running, and the update checks the job service again after setting the hold, under the same lock a loop holds (`Updater.Guard`, the loop's `Hooks.Guard`) from reading the hold through starting its test (a branch update starts no job and only reads the hold), so the hold is set only between two starts (a job that started makes it wait and releases the hold unless it is its own). A newer Factory package is known only by installing it, so that look holds the projects just for the install, with no job running, never while it waits. A move cut short (`updating_to` set at the next start) puts the release copy back from `updating-from.txt` (or, without a note, for the first project the recorded commit when its copy has it) and is tried again; the new tag is never recorded as running, and when the undo cannot be done `Begin` fails, keeps `updating_to` and the note, and the update retries it on every pass before it looks at anything else. A move that cannot be undone here is let go: with no note and a recorded commit the copy lacks (nothing moved under this program), or with a note for a project the file no longer has, `updating_to` is cleared (the note dropped) with a message and the record is refreshed from the copy. The new program's own `daemon check` must pass for each project that runs before the start path is replaced (exit 75); a refused release is remembered (`update-failed.txt`, and `tools.json`'s `package` and `package_failure`) and not tried again. A project release is tried once under a package already recorded in `package_failure`: if it passes, the refusal is cleared; if it fails, it rolls back, records no tag in `update-failed.txt`, and the pair is kept in `package_failure.tags` (the look skips it, so nothing is held for or installed again) until a newer tag or another placed package.
* Projects that share one daemon must accept the same Factory package; if their placed packages differ, the daemon keeps its release and `daemon check` names the project that needs its own daemon.
* Scheduled runs, reviews and map audits are `Hooks` of the loop that are not set yet (`StartUp`, `Sweeps`, `Reviews`, `Prepare`); a nil hook is skipped.
* The project's facts: `[daemon]` of its `factory.toml` (`queue/facts.go`: owner, accept label, the four hidden marker names, session bot, release lines; every key required but the lines), with the target, draft marker and landing bot read from `[plan]` and `[landing]`. The host's: the daemon file (`daemon/hostfile.go`: the daemon's folder, job service client, optional `[logstore]` and `[update]`, and a `[[project]]` for each project: repo, installed release, job folder, clone, job kind, log-store place, the App's client id and key file).
* `landing daemon check` reads, prints which daemon serves which project and what each would do next, refuses a project, folder, job kind or log-store place listed twice, and writes nothing. `daemon run` and the update's check of one project (`--file F --project P`) load the other daemon files of the file's folder (one that does not load is left out and named, never an error) and refuse what their own file shares with one of them (a project, a folder including a daemon's own, a job kind, a log-store place) with the same words.

## Runs on
The CI box (Linux). Windows and macOS build and test it; tests that need a shell or git rigs skip where they cannot run.

## Used by
A project's service manager (`landing daemon run --file FILE`), its release request (`landing request-release`), the owner and the agents' pull request watch (`landing watch`).

## Touches
GitHub as the project's App (`internal/githubapp`, statuses and comments with the landing bot, branch updates and pushes with a contents token), the job service (`job-runner`, [job-runner](job-runner.md)), the log store (`cistore`, [cistore](cistore.md)), git, and the project's folders. The test it starts is [landing](landing.md).

## Gotchas
* The daemon's output is the Python daemon's, byte for byte, where a reader depends on it: statuses, the comments and their hidden markers (a string as Python's `json.dumps` writes it, every character outside printable ASCII as `\uXXXX`; a whole cost stays whole), the request file's time (`isoformat`: six digits of fraction, none for a whole second) and the order the held-back reasons are said. Known differences, all on input no job writes: a result whose cost is a string is an unusable result here (the Python's pass failed on it every time), and a result with no outcome says `Not landed ()`, the Python's `Not landed (None)`; the release note is the same JSON with other spacing.
* A cut-short review marker counts as not read (the Python's check never fired).
* A failed install on the package path is transient (no release to name): it is recorded on the project path and tried again.
* A failed project release leaves `.fomo/` at the newer package; the next look may then try that package with the old release.
* A status text over 140 characters and a refusal text over 300 are cut by characters, as GitHub's clients do.
* A test of a release rig needs `git` and a local bare repository standing for GitHub; the rigs skip on Windows where noted.
* With two landing lines, a tag made by the first is the landing's release even when a later line fails: the error is said, the comment gives the tag and the update is forced. A release reads its changelog and change files as Python read them as text (CRLF and CR end a line as LF does).
* A project's `touched_by` must be rewritten by hand from a lookahead pattern; the proof compared the rewritten ones with the Python's on real diffs and edge paths.

## Avoid
* Setting the loop's `Hooks` as a whole: `Update` and `Guard` are set by the self-update wiring, and a new hook set must keep them.
* A project's name, label, path or test wording in the Go code or its tests: each is the project's own setting.
* A global in the loop: a daemon runs one loop for each project in one process.

## Removed
None known.

## Quality
* **What matters most:** reliability first (nothing is posted twice, no release without its tag, no merge before an older one), then compatibility with the readers of old comments and statuses, maintainability, performance.
* **Invariants:** None known.
* **Evidence a change needs:** the review run, `go test -race ./internal/landing/... ./cmd/landing`, `map-check check` and `coupling`; a change to a decision, a status text, a comment or a release is shown by a test that builds the input and checks the exact output (a status or comment text, a tag's text); while a project still runs the Python daemon, by giving both the same input and comparing their outputs.
* **Only the owner checks:** None known.
