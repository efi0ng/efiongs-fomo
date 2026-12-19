MINOR
* New optional `[landing]` key `suite_workers`: the suite's worker count. With it, the pinned `pod-check` reads a pod with `reading --max-workers <suite_workers>`, so a host is judged on the CPUs the suite loads; without it (or 0) the reading loads every usable CPU, as before. A negative value is refused.
* A pod refused as busy is reported with its whole reading: host CPUs, load, free CPUs, workers and slowdown.
