---
paths:
  - cmd/landing
  - internal/landing
---
# landing

## What it is
The job that tests a pull request before it merges, or the whole suite of a branch, on a pod it leases from the pool. One program, `cmd/landing`, over `internal/landing`; every project fact is the `[landing]` table of the installed release's `factory.toml` (`settings.go`: required keys refused by name, other tools' tables ignored, `[landing.limits]` for the host's and the lease's limits; optional `exclude_providers`, `pod_env`, `before_pod`, `pod_check`, `prose_only`, `after_pass`, `reading_command`, `ready_key`, `suite_workers`). Nothing from the pull request's tree changes a setting, the spend ceiling or the author.

* `landing test --dir D --target B`: the daemon's job for the request in `D/landing.json` (`request.go`); its result goes to `D/<job id>.json` and its stage words into `landing.json` as it runs. `landing suite --dir D --target B [--log-prefix P]` (and `test`, with the same option): `P` is the project's place in the log store where `jobs/` and `scheduled/` are written, default `.`. `landing suite`: the whole suite of the target's head in the clone `D/jobs-work`; its answer is `D/full-suite/job.json` (`started`, then `head`, `code` and `result`, or `not_started`) and `result.json`. `landing run`: either, by hand (`--suite`, or the request's fields). `landing scheduled-check NAME --dir D [--release DIR]`: the job of a project's own scheduled check ([landing daemon](landing-daemon.md)): it runs the command that the release's `[[daemon.check]]` lists under NAME, never one from the command line, and writes `D/NAME/job.json` (a failed check is an answer). `landing pod SPEC`: the command the lease runs on the pod it holds; nobody types it.
* A run: `Prepare` (`prepare.go`: the deploy key checked against the host's proof, the one-run settings `settings.once.env` taken by rename, the clone at exactly the pinned head, the base, the trial merge, the scope, the spend cap), then `Rent` (`rent.go`: the lease inside the job, through `internal/lease`, the pod command `landing pod` with a `spec.json` holding no secret), then the verdict (`verdict.go`, `job.go`) and the document (`document.go`).
* Scope (`scope.go`): the merged commit's own scope command, run in a temporary worktree as `scope_user` through `sudo -n -H -u` where the host has that user and the process is not it, as the process itself where there is none, never as root; kept environment `PATH`, `SYSTEMROOT`, `HOME`, `USERPROFILE`, `XDG_CONFIG_HOME`, `GIT_CONFIG_NOSYSTEM`, `GIT_CONFIG_GLOBAL`; the `scope_seconds` limit. A failed, contradictory or uncovered scope is `full`. The host's floor (`floor_paths`, `floor_tests`) holds; a cards-only diff is `none` with the note `cards only`; an empty diff is `none` only on `audit_branch_prefix`. In path globs `*` stays inside a folder and `**` crosses.
* Static-only retest (`static.go`): the head merges exactly (parent, base); the parent has the landing bot's newest `landing/tests` status, a success on an ancestor of the base; only prose changed since (`prose_only` command, NUL-separated paths on stdin); the merge of parent and base equals the head's tree.
* The daemon's decisions, its loop, releases and self-update are on the [landing daemon](landing-daemon.md) card. The `Tests passed on <commit>` text has one definition (`status.go`), read by the daemon and by the static-only retest.
* The spend ceiling (`spend.go`) is read from `HEAD:factory.toml` at an annotated tag matching `release_tags`, else `origin/<target>:factory.toml`; with neither an approved ceiling nor an approved default to read the run refuses; a whole suite's cap is held to the ceiling too; the floor is $0.10. The lease's highest hourly price is derived from `pod_cap_seconds`.
* The verdict: a pod's `result.json` counts only when it is a result, its outcome is the exit status's (with the connection lost, its own), it is of the pinned head and base, and its figures fit its outcome; a green stands only on a result that counts, else `result_unreadable`; a red that does not count stays red with `result_read` false, unless the result.json is there but is no result: that is `result_unreadable` under any exit status. A failed suite is excused only when every failure passed its rerun or is accepted. `after_pass` runs after a counted `tested` that had a pod, with `LANDING_*` variables, and its failure changes nothing (`slow_tests_filed` says how it ended). Measures and Cause come from `internal/quality`, read with the release's settings.
* The result document keeps every key of the Python job's, null where unknown; its last stdout line is `result: <json>`; it is saved at `jobs/<run id>.json` in ci-logs (`scheduled/<run id>/job.json` for a suite), below `--log-prefix` (as are a suite's pod artifacts), whenever the run got a run id, also when it stopped. Exit status: 0 counted (a suite's job: 0 once its answer is written), 1 stopped or not counted, 2 usage, 10, 11, 12, 13, 14, 15, 16 and 20 the pod's outcomes (`ExitCodes`).
* Pod paths: `/root/.ssh/deploy`, `/work/ci/<start script name>`, `/work/ci/scope.env`, `/work/out`, `/work/job-logs`, `/root/.ci/job.json` (0600), `/usr/local/bin/cistore`. `outcome.json` is `{code, result, fitness, ci_logs}`. After a lost connection the `written` event is checked with `get --sha256`, else the host's own upload is used; only `cistore wait`'s `event` answer is provenance.
* The pod's reading (`reading.go`): `reading_command` when set, else the release's pinned `pod-check` (linux-amd64, from `.fomo`'s pin): fetched once to `/work/bin/pod-check` from the pinned suite's release with `curl`, checked with `sha256sum`, then `reading`, with `--max-workers <suite_workers>` when the table sets it (else every usable CPU is loaded, which judges a large host on more CPUs than the suite uses). The lease and `landing pod` run the same command. A release that pins no `pod-check` stops the job before it rents.

## Runs on
The CI box (Linux, beside the broker and the pool login); `landing pod` runs there too, as the lease's child. Windows and macOS build and test it: the scope's sudo and user lookup are guarded by the host's own answers, and tests that need `sh` skip on Windows.

## Used by
The [landing daemon](landing-daemon.md): one loop for each project starts `test` through `job-runner` as a job-service kind with `--dir` and `--target`, and reads and clears the files above in the slot's order (request file, pending status, job; the result's comment, then its status, then its files go). A project that still runs the Python daemon starts the same command lines.

## Touches
`internal/lease` and the pool's broker (`internal/pool/client`, see [pod-pool](pod-pool.md)); `internal/podssh` for the pod; `cistore` for the job's token, the logs and the record, and for the daemon's schedules (`Cistore.Sync`, and `PutIfAbsent` for a day's claim) ([cistore](cistore.md)); `internal/quality` for Measures and Cause ([quality](quality.md)); `internal/githubapp` for a commit's statuses (read only, [plan](plan.md)); the release's `factory.toml`; git.

## Gotchas
* A local clone copies unreachable objects: a test of a force-pushed head needs `gc --prune=now` on the origin.
* A scope child that outlives the kill holds the run unless the command has a `WaitDelay`.
* Only an annotated tag is a release for the spend ceiling.
* The pod image holds no `pod-check`: a bare `pod-check reading` exits 127 on every pod, and each is dropped as late (FOMO-191).
* The by-hand mode that merged and pushed the target is not here: outcome `landed` and exit status 30 stay in the tables for readers of old records and are never produced; a pod that says it landed in a pull request test is `result_unreadable`.
* The caller's outcome overrides the result file's when `internal/quality` reads a landing ([quality](quality.md)).
* A stop interrupts the job's process tree, then kills it after `grace_seconds` ([job-runner](job-runner.md)); the lease releases its pod on the interrupt.
* `deploy_key` and `deploy_key_proof` are paths on the host that lands: `Load` takes one absolute there (`/`-rooted) or on the reading machine, so a watch on Windows reads a Linux project's settings; a relative one is refused everywhere (FOMO-217).

## Avoid
None known.

## Removed
The by-hand merge and push of the target.

## Quality
* **What matters most:** reliability first (a verdict rests on a result that counts), then compatibility, maintainability, performance.
* **Invariants:** None known.
* **Evidence a change needs:** the review run, `go test -race ./internal/landing ./cmd/landing` (the git and scope rig tests skip on Windows: proved on Linux), `map-check check` and `coupling`.
* **Only the owner checks:** None known.
