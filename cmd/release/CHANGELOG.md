# release changelog

## 0.1.0

New tool `release`, which takes over the release program and the change check that were internal to this repository (`internal/release`, `internal/changecheck`, now gone) so that `efiongs-fomo-agents` can run them too: `release prepare`, `release check --base REF`, `release build` and `release manifest`, with the messages, exit codes and arguments they had. The rule comes from `release.toml` at the root of the repository (the suite's: `kind = "tools"`; the package's: `kind = "package"` with its `paths`, one version `vX.Y.Z`, `changes/<name>.md` and a `CHANGELOG.md`). With no readable `release.toml` every command exits 2 and writes nothing.
