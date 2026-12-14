---
paths:
  - cmd/pod-check
  - cmd/soak-check
---
# pod-check and soak-check

## What it is
Two small stand-alone checks that read and decide nothing beyond their own answer. Neither imports a package of `internal/`.

* `pod-check reading [--max-workers N]`: prints one JSON line on how busy the machine's host is: `host_cpus`, the 1-minute `load`, `free` (CPUs less load), the `workers` used, the timing of the same CPU burn on one worker (`single_s`) and on every usable CPU at once (`parallel_s`), and their ratio `slowdown`. It reads `/proc` and the cgroup, so it is Linux only (`machine.go`, `reading.go`, `burn.go`).
* `soak-check --base REF --path PATH... --records REF --glob GLOB [--head REF] [--where KEY=VALUE]... [--commit-key KEY]`: refuses a branch whose counted files changed since the merge base unless a record shows they were tested as they are. A counted file is an exact path, a directory prefix ending in `/`, or a glob. A record is a JSON file on the git ref `--records` matching `--glob`, holding every `--where` pair as a top-level string and naming an existing commit in `--commit-key` (default `commit`), at which the counted files are identical (same blob ids) to `--head`'s. Records are read with git; nothing is checked out (`main.go`, `git.go`).

## Runs on
`pod-check` on the rented machine it measures (Linux). `soak-check` anywhere `git` is on the path, in a checkout that has the base and records refs fetched.

## Used by
No other tool of this repository calls them; a project's own scripts and checks do.

## Touches
`/proc/loadavg`, `/proc/self/status` and `/sys/fs/cgroup/cpu.max`; `git` and the records ref.

## Gotchas
* Inside a pod, load and CPU count are the whole host's, so `free` shows the neighbours' use. The usable CPUs are the cgroup quota (rounded up) when one is set, else the affinity count, which ignores the quota.
* `soak-check` needs the records ref and the base fetched: a missing records ref or merge base is exit 2, not a refusal.
* Exit codes of `soak-check`: 0 nothing counted changed or a record covers it, 1 refused, 2 usage or a git error. `pod-check`: 0 printed, 1 the machine could not be read, 2 usage.

## Avoid
* A threshold or a decision in `pod-check`: it only reports.

## Removed
None known.

## Quality
Not assessed.
