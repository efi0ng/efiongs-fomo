# release changelog

## 0.2.2

- Built with the module's new requirements (age and terminal input, for `ci-box computer`); nothing in what it does changes.

## 0.2.1

Starts its programs through the Factory's command starter, so a program started by one with no console window opens none. Nothing else changes.

## 0.2.0

`release build` leaves out the Mac Monitor, whose window is cgo code, and `release build --mac` makes only that, with cgo, and only on a Mac. The Windows Monitor is built as a window program (no console of its own). `release manifest` names a missing binary, the Mac Monitor included, and writes nothing, so a release cannot be published without the Mac file. The release workflow builds the Mac Monitor on a Mac runner and adds it to the release before the manifest.

The suite's shared dependency list changed (the Monitor's window libraries were added), which gives every tool a new version number. What this tool does has not changed.

## 0.1.0

New tool `release`, which takes over the release program and the change check that were internal to this repository (`internal/release`, `internal/changecheck`, now gone) so that `efiongs-fomo-agents` can run them too: `release prepare`, `release check --base REF`, `release build` and `release manifest`, with the messages, exit codes and arguments they had. The rule comes from `release.toml` at the root of the repository (the suite's: `kind = "tools"`; the package's: `kind = "package"` with its `paths`, one version `vX.Y.Z`, `changes/<name>.md` and a `CHANGELOG.md`). With no readable `release.toml` every command exits 2 and writes nothing.
