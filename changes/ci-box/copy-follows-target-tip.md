MINOR
`start` with no `--ref` clones the tip of `--target` (default `master`); the "newest tooling release" lookup and its refusal are gone, and `[landing] release_tags` is no longer read. The `tooling:` line of `status` names the commit the daemon's copy is at, not a tag. The spend ceiling that `settings set` checks is read from `origin/<target>` fetched first, not from a tag or `HEAD`.
