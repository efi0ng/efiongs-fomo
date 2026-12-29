PATCH

`map-check invariants` finds a file whose path starts with a dot (`.github/workflows/release.yml`, `./src/thing.go`) when a BEHAVIOUR decision names it. Before, it cut the dot and answered "names no path that exists in the repository".
