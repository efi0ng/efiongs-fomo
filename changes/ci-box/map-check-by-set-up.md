MAJOR
Set-up installs the pinned map-check beside the audit program on a box that lists the audit job, so the daily map pass finds it with no project setting.

The daemon runs map-audit and map-check by bare name. A project's [daemon.audit] table no longer takes `program` or `map_check`: the reader refuses either key by name. Remove both keys, and any shim or wrapper that put map-check on the daemon's path, before taking this release.

The map pass is renamed `map-caretaker`: the job kind and task are `map-caretaker`, the box table is `[map_caretaker]`, the program set-up installs is `map-caretaker`, and the job's keys are `MAP_CARETAKER_APP_KEY` and `MAP_CARETAKER_CLIENT_ID`. No old name is accepted: a box file with `kind = "map-audit"` or `[map_audit]` is refused by name. A project renames its kind, task, table and keys in one change, and its `[daemon] tools` list renames `map-audit` too. Then it closes every open issue with an old title ("Map audit stopped", "... could not shorten ...", "... left out its edit ...", "... no good run ..") and rebuilds its box (`ci-box stop`, then `ci-box start`): a set-up rerun does not work, as it runs from the old copy.

The map caretaker job's `args_match` also allows one digits argument, a dropped pull request's number, after the run id and the card.
