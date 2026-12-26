---
paths:
  - cmd/pod-check
---
# pod-check

## What it is
A small stand-alone check that reads and decides nothing beyond its own answer. It imports no package of `internal/`.

* `pod-check reading [--max-workers N]`: prints one JSON line on how busy the machine's host is: `host_cpus`, the 1-minute `load`, `free` (CPUs less load), the `workers` used, the timing of the same CPU burn on one worker (`single_s`) and on every usable CPU at once (`parallel_s`), and their ratio `slowdown`. It reads `/proc` and the cgroup, so it is Linux only (`machine.go`, `reading.go`, `burn.go`).

## Runs on
The rented machine it measures (Linux).

## Used by
No other tool of this repository calls it; a project's own scripts and checks do.

## Touches
`/proc/loadavg`, `/proc/self/status` and `/sys/fs/cgroup/cpu.max`.

## Gotchas
* Inside a pod, load and CPU count are the whole host's, so `free` shows the neighbours' use. The usable CPUs are the cgroup quota (rounded up) when one is set, else the affinity count, which ignores the quota.
* Exit codes: 0 printed, 1 the machine could not be read, 2 usage.

## Avoid
* A threshold or a decision in `pod-check`: it only reports.

## Removed
None known.

## Quality
Not assessed.
