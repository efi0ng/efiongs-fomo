# landing changelog

## 0.2.0

* New optional `[landing]` key `suite_workers`: the suite's worker count. With it, the pinned `pod-check` reads a pod with `reading --max-workers <suite_workers>`, so a host is judged on the CPUs the suite loads; without it (or 0) the reading loads every usable CPU, as before. A negative value is refused.
* A pod refused as busy is reported with its whole reading: host CPUs, load, free CPUs, workers and slowdown.

## 0.1.2

* The pinned `pod-check` download is checked by comparing the sum `sha256sum` prints with the pinned one, so the reading command works with the GNU and the macOS `sha256sum` (macOS has no `--status`). A wrong sum is still never kept or run.

## 0.1.1

* With no `reading_command`, a pod is read with the release's pinned `pod-check` (linux-amd64): the reading command fetches it to `/work/bin/pod-check` from the pinned suite's release, checks its sha-256, then runs `pod-check reading`. The pod image needs `curl` and `sha256sum`, not `pod-check`. A release whose package pins no `pod-check` stops the job before it rents.
* A pod dropped at its ready limit is named with the last read that failed on its own (for example `exit status 127`), not with the read the limit cut off (`i/o timeout`).

## 0.1.0

New suite tool: the job that tests a pull request before it merges, or the whole suite of a branch, on a pod it leases from the pool. `landing test --dir DIR --target BRANCH` is the daemon's job for the request in `DIR/landing.json` (the result goes to `DIR/<job id>.json`); `landing suite --dir DIR --target BRANCH` is the whole-suite run (its answer is `DIR/full-suite/job.json`); `landing run` is either by hand; `landing pod SPEC` is the command the lease runs on the pod it holds. Every project fact is the `[landing]` table of the installed release's `factory.toml`; the pool, pod key and log store come from options or `LANDING_*` variables (`landing --help`). A result counts only with the pod's exit status, the pinned commits and fitting figures; the last output line is `result: ` and the result document, which is also kept in ci-logs (`jobs/<run id>.json`, `scheduled/<run id>/job.json` for a suite). Exit status 0 counted, 1 stopped or not counted, 2 usage, 10-16 and 20 the pod's outcomes. `after_pass` runs after a counted test and only reports.
