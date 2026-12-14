---
paths:
  - cmd/review
  - internal/review
---
# review

## What it is
A code review of a branch on a leased pod, with the project's own commands for the coding agent. One program, `cmd/review`; its config (`--config`, TOML) holds every limit, requires all of them and refuses unknown keys. Full flags, config and the result file: `cmd/review/README.md`; prompt templates: `cmd/review/prompts.md`.

* `run`: leases a pod ([pod-pool](pod-pool.md)), uploads the keys as files, clones the branch, runs `setup`, `install`, `check`, then the harness on the review prompt. It then runs each `[[tests]]` entry, a second harness pass that judges each failing test (code bug or wrong test), brings the record back, scrubs it, keeps it and releases the lease (`internal/review/run`).
* `session`: the same lease, limits, scrub and result with one headless pass that may edit the clone, then the project's `commands.after` once on what it left.
* `needed`: `yes N` or `no N`: whether the branch adds at least `--min-lines` lines of code outside `--exclude` (`internal/review/needed`).
* `rate`: summarises a folder of records: findings by kind, confirmed code bugs, the wrong-test rate (`internal/review/rate`).
* Parts of the run: `findings` (the harness's `findings.json`; a correctness finding is confirmed only when its test failed and was judged a code bug), `triage`, `testrun` with `pytest` and `gotest` (output readers for the two test formats), `harness` (the model's usage and spend read from its JSON event stream), `scrub` (removes secrets' text from everything kept), `publish` (pushes a record to a branch with git), `result` (the result JSON and record layout), `config`.

## Runs on
The caller's machine (any OS; `git` and `ssh` on the path for pushing a record); the review itself runs on the leased pod, whose image must hold `git` and an ssh client.

## Used by
A project's review job and its quick checks (`needed`, `rate`), run from a session or the daemon.

## Touches
The pool's broker (requests, renews and releases a lease), the pod over SSH ([pod-pool](pod-pool.md) `podssh`), the project's repository (deploy key), and a record folder or records branch. `internal/review/scrub` is also used by `internal/devpod` ([dev-pod](dev-pod.md)).

## Gotchas
* The request goes in rounds (`internal/pool/rounds`). Only the pool's own final "no pod" is exit 3 with nothing leased; any other end of a request (a round's deadline, an interrupt, a lost connection) is exit 1 with no result, because a pod may already have been granted.
* One paid run per head: `run` is refused (exit 3) when `--result` already exists.
* Exit codes of `run` and `session`: 0 it ran (findings and red tests included), 1 a pod was leased and it did not run, 2 usage, 3 refused.
* The second pass must not edit: if the clone or the catching-test folders differ after it, its verdicts are dropped.
* A record that cannot be scrubbed is not pushed; only its outcome is.
* The model's spend is read from `message_end` events of its JSON stream, and a model the harness gives no cost for is marked unpriced, so the spend cap cannot apply to it.
* A stop (inactivity, pod cap, spend cap, refused renewal, interrupt, SIGTERM, SIGHUP) releases the lease within a minute whether or not the stuck command returns; SIGPIPE is ignored.
* With `[[tests]]` an older `review` refuses the key as unknown, so a project moves its pin before adding it.

## Avoid
* A key's text on a command line, in the result or in a record: keys go up as mode-600 files and are scrubbed from everything kept.

## Removed
None known.

## Quality
Not assessed.
