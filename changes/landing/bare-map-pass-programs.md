MAJOR
The daemon runs map-audit and map-check by bare name (set-up installs both in the box's program folder). A [daemon.audit] table with `program` or `map_check` is now refused by name. Remove both keys, and any shim or wrapper that put map-check on the daemon's path, before taking this release.
