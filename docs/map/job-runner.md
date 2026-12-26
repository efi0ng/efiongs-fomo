---
paths:
  - cmd/job-runner
  - internal/jobs
---
# job-runner

## What it is
The job service: it runs a project's long jobs as child processes and keeps each job's state in its own JetStream bucket (`jobs`) on the pool's broker. One program, `cmd/job-runner`; its TOML file (`--config`) gives `grace_seconds`, `log_dir`, the `[broker]`, the `[kinds.<name>]` it may run and, on a product box, `box`. Only `box` and a kind's `args` and `args_match` may be left out; unknown keys are refused. The header of `cmd/job-runner/main.go` shows a file.

* `serve`: answers `jobs.start`, `jobs.get`, `jobs.list` and `jobs.stop` (`internal/jobs/service.go`, subjects in `protocol.go`). It is the only writer of the bucket. With `box`, its subjects are `jobs.<box>.*` and its bucket `jobs-<box>` (`box.go`), so one broker serves the central Droplet's service and every [product box](product-box.md)'s.
* `start ID KIND [ARG...]`, `get ID`, `list`, `stop [ID]` (no ID: every running job): the callers, each with `--json` and `--timeout`.
* A kind fixes the command, its working folder, its time limit and the only arguments a start may add: each exactly as written in the file, or (`args_match`) matching one of the kind's patterns whole (anchored; a pattern that does not compile is refused at load). A start names a kind and an id; it never carries a command.
* A job's states: `running`, `ended` (with its exit code), `killed` (at its time limit), `stopped` (by `jobs.stop` or because the service ended) and `unknown` (recorded as running and its process gone when the service opened). Each job's output is `<log_dir>/<id>.log`.

## Runs on
The CI box, beside the broker, and each product box, over the central broker; the callers run on any machine whose login reaches the subjects (Windows and Unix: `proc_unix.go`, `proc_windows.go`).

## Used by
Whatever holds the job caller login (`jobcaller.json` from `pod-pool broker-config`): it starts and watches the project's long jobs. The central daemon calls each product box's service with it.

## Touches
The pool's broker and its `jobs` bucket (logins from `pod-pool broker-config`, see [pod-pool](pod-pool.md)); the child processes and their log files.

## Gotchas
* An id the service already knows returns its record and starts nothing, so a retried start is safe. The start is held under one lock so an id never starts twice.
* On open the service closes the records of jobs whose process is gone and keeps watching any still running (adopts them). An adopted job has no time limit (it ran in the service that started it) and, ending by itself, is `unknown`; on Windows no job is adopted (the job object kills its processes with the service).
* A stop or the time limit interrupts the job's process tree, then kills it after `grace_seconds`. On Windows the interrupt is Ctrl-Break, which reaches only a job that shares the service's console; under a service with none the job ends at the kill.
* `internal/jobs`' process code is shared with the Monitor: `StartHidden` starts a tree with no console window (the Monitor's buttons; `startTree` adds its flags to those of a command made by the [starter](program-starts.md)), and on Windows the job object lets a member that asks leave it (`JOB_OBJECT_LIMIT_BREAKAWAY_OK`), which only the Monitor's update does, so the window it starts outlives the update. A job of the service never asks, so it still ends with its tree.
* Only the job-service login may write the bucket. The broker gives the central job caller login `jobs.start|get|list|stop`, the same of each product box with its stage and end subjects, and nothing else; a box's own caller login may only list; agents and the monitor get no jobs.
* The central daemon reads a refused start whose reason holds `jobs.ArgumentNotAllowed` as a box on an older Factory release: keep those words.
* Exit codes: 0 done, 1 the call failed, was refused or got no answer, 2 usage or config, 3 `get` or `stop` named an id the service has no record of.

## Avoid
* A command or a folder taken from a caller: both belong to the kind.
* A secret in a start's arguments: a job reads its keys from the box's files.

## Removed
None known.

## Quality
Not assessed.
