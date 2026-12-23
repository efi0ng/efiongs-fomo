MAJOR
Set-up installs the pinned map-check beside the audit program on a box that lists the audit job, so the daily map pass finds it with no project setting.

The daemon runs map-audit and map-check by bare name. A project's [daemon.audit] table no longer takes `program` or `map_check`: the reader refuses either key by name. Remove both keys, and any shim or wrapper that put map-check on the daemon's path, before taking this release.
