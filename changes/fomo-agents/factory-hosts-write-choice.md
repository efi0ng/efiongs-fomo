MINOR
`host set --keep` writes nothing when a host file of the lookup (the user's or the machine-wide one) already holds a choice (`host: kept <file>: ...`): a Factory set-up's call, so a host's own `package` stands and no per-user file shadows a machine-wide choice. A host file that does not parse stops it with its path and the error.
