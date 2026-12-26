MINOR
The job file may set `box = "<name>"`: the service and its callers then use the subjects `jobs.<name>.start`, `get`, `list` and `stop` and the bucket `jobs-<name>`, so job services on one broker do not answer each other. Without the key nothing changes.
