MINOR
The Monitor follows the newest Factory release, not a project's package: it updates with no project that has an `[agents]` table, never moves to an older release by itself (the "Last update" row says when the newest one is older), and every part of the update runs even when another fails.

Before the Monitor swaps to a new release, the new Monitor checks this PC's `monitor.toml` (a check that reads the settings and nothing else, with no window): a release that refuses the file is not swapped in, the old window is never ended, and the "Last update" row says why until Install succeeds or a newer release replaces it. Install checks again; Go back runs no check. A release that failed to start keeps its reason on the row the same way.
