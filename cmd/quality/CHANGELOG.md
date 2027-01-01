# quality changelog

## 0.5.1

- Built with the module's new requirements (age and terminal input, for `ci-box computer`); nothing in what it does changes.

## 0.5.0

Also reads `settings.<identity>.env` from the Factory's secrets folder, after `secrets.<identity>.env` and winning over it; nothing needs to move; on Windows, a name in the checkout's `.env` and two spellings of a name in one file now match in any case.

## 0.4.4

Rebuilt with the Linear client whose open filter leaves out Duplicate issues. Nothing else changes in this tool.

## 0.4.3

A relative `SETTINGS_FILE` or `SECRETS_FILES` path written in a checkout's `.env` is now read from that checkout's folder, not from the folder the command runs in. Absolute paths and paths set in the environment are as before.

## 0.4.2

No change in what it does: it imports packages that gained the Factory host file's place and reader (`machinedir.HostFiles`, `agentconf.ReadHost`).

## 0.4.1

The shared identity check moved into the secrets package; no change in behaviour.

## 0.4.0

The default folders are the Factory's own, under one machine folder (`efiongs-fomo` in the local app data folder on Windows, in the user config folder elsewhere); an older folder is used while it exists and the new one does not. Downloaded programs start afresh in the Factory's cache folder. `AFT_CACHE` and every path setting still win.

## 0.3.0

`quality` judges test times from a timing log the project's runner writes (JSON lines: a `run` line and a `test` line per test; the format is on the quality card). New commands: `times LOG|latest` (the time report, report only), `slow --ci-logs FOLDER` (the slow tests, worked out from the landing runs' logs), `new-tests` (the new tests against their caps), `rerun-ids` (the failed tests a project may rerun) and `lists` (parses the known-flaky list, the budgets file and the approved-slow list). `quality report` gains a "Slow tests" section and a `slow_tests` JSON member when the settings name a budgets file. New optional `[quality]` keys: `time_budgets`, `slow_approved`, `timing_dir`, `tests_failed_status` (default 1). Nothing changes for a project that sets none of them.

## 0.2.2

Starts its programs through the Factory's command starter, so a program started by one with no console window opens none. Nothing else changes.

## 0.2.1

The suite's shared dependency list changed (the Monitor's window libraries were added), which gives every tool a new version number. What this tool does has not changed.

## 0.2.0

Reading the known-flaky list at a commit can be given a limit (`KnownFlakyAtCtx`): a git call that outlives its context fails, and so does the read. `quality report` and the landing job read it as before, with no limit.

## 0.1.0

New tool `quality`, the quality measures of a project's landings in Go.

`quality landing --root DIR --base REF --head REF` prints one landing's figures (net tests, test and code lines, tests per code line, pod bring-up and suite seconds, set-up share) and, for a red run, its cause as `[name, why]`, as JSON; it exits 0 with every key whatever it could not find (null), and 2 only for a wrong command line or a settings file it cannot use. `--outcome` replaces the result's outcome.

`quality report --ci-logs FOLDER` prints the quality report of a project: net tests per plan, week and day (with the test functions on the target at each period's last commit), failures per untouched test, red landings by cause, pod time of one landing scope and the defects found after landing. Options: `--until DAY`, `--json`, `--html FILE` (one self-contained page with three charts and no script, overwritten in place; refused with `--json`), `--root` (default: the git top level of the current directory), `--target` (default `origin/` and the settings file's `[plan] base`; required when the file has no `[plan] base`) and `--scope` (default `full`; the scopes of the settings' scope family are one). `--ci-logs` names the local copy of the run records and is required: the tool reads it and never syncs it. The defects are read from Linear, read only, with the login found from `--root` (the environment, the files `SECRETS_FILES` and `SETTINGS_FILE` name, then `.env` in `--root`); without a login, or without `defect_label` in the settings, that measure prints "not measured" and the rest still prints. The report text and page are written with LF line endings on every platform (a Windows run of the earlier script wrote CRLF). Numbers print as Python printed them: a whole number as itself, a fraction with one decimal in the tables, and the median of an odd count of whole numbers stays whole.

The project's facts (test folder and test-definition pattern, the pattern that names a failed test id's file, output patterns, error-text rules, download wordings, merge titles, the paths of the causes labels and the known-flaky list, the scope family, and for `report` the optional `defect_label`) are the `[quality]` table of its `factory.toml`, with its top-level `linear_team` and `linear_label`; a missing or bad table is refused by name. `defect_label` is the Linear label, with `linear_label`, of the issues that record a defect found after landing. The test functions on the target are counted from the lines of the test folder at each commit, the same on every platform. The cause names and the order of the rules are the tool's own: a person's label, the time gate, a static check (pod trouble when every failed line is a download), branch-caused, no failing test named, every failure on the known-flaky list, the settings' error-text rules, unclassified.
