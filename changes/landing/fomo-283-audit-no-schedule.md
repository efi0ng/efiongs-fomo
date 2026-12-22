PATCH
`[daemon.audit] land = true` with no `map-audit` schedule in the daemon's file no longer refuses the project: `daemon check` passes with a note that no audit lands, and the daemon says it at start. A release that turns `land` on and adds the schedule now installs.
