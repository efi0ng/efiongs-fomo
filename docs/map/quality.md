---
paths:
  - cmd/quality
  - internal/quality
---
# quality

## What it is
The quality measures of a project's landings, as one Go tool: `quality landing` and `quality report`, run as `.fomo-bin/fomo quality` once a project's pin names it. It replaces a Python report; that report was compared with this one on a project's real records and the outputs matched, apart from line endings (the Python wrote CRLF on Windows; this writes the report text and page with LF on every platform). Help is Go's own layout.

* `cmd/quality`: the shell: version, flag parsing and exit codes (0 done, 2 a wrong command line or unusable settings).
* `internal/quality`: the logic, open to a later use by the landing in the same module. Settings: `settings.go`. The reading of runs, jobs, soak folders and the two TOML lists: `reader.go`, `flaky.go`, `defects.go`. The history and measures: `history.go`, `measures.go`. The cause rules: `causes.go`. Text, JSON and the page: `render.go`, `json.go`, `page.go`, with Python's number rules in `num.go`.
* `landing --root DIR --base REF --head REF`: one landing's figures (net tests, test and code lines, tests per code line, pod bring-up and suite seconds, set-up share) and, for a red run, its cause as `[name, why]`, as JSON. Optional `--result`, `--outcome` (replaces the result's), `--log`, `--out`, `--run-id`, `--flaky-ref`, `--config`. It reads no Linear.
* `report --ci-logs FOLDER`: net tests per plan, week and day, failures per untouched test, red landings by cause, pod time of one scope and, from Linear, the defects found after landing. Options `--until`, `--json`, `--html FILE`, `--root`, `--target`, `--scope`, `--config`. `--target` defaults to `origin/<[plan] base>` from the same settings file; with neither a `[plan] base` nor `--target` it exits 2 saying so. `quality.Load` reads `plan.base` itself, not through `planconf`, which reads only the root's `factory.toml` and validates the whole table.
* Settings: the `[quality]` table of the project's `factory.toml` (or `--config FILE`) and its top-level `linear_team` and `linear_label`. Keys: `test_dir`, `test_suffix`, `test_file` (required: a pattern whose group 1 is a failed test id's file; an id it does not match is its own file), `code_suffixes`, `test_definition`, `suite_output`, `static_output`, `failed_test`, `error_line`, `static_failed`, `[[quality.downloads]]` (`lines`, `then`), `[[quality.error_rules]]` (`pattern`, `cause`, `reason`), `merge_titles` (named group `slug`, optional `run`), `causes_labels`, `known_flaky`, and optional `scope_family` and `defect_label`. A missing or bad table, or a `test_file` missing or without a group, is refused by name, exit 2; an unknown key inside `[quality]` is refused.
* Fixed in Go, not settings: the eight cause names (`branch-caused`, `load or timing`, `portability`, `time gate`, `static check`, `pod trouble`, `test defect`, `unclassified`; settings' rules may name only these, as readers parse them back), the order of the rules (a person's label, the time gate, a static check, branch-caused, no failing test named, every failure on the known-flaky list, the settings' error-text rules, unclassified), the run id shape, the outcome names, the `result.json` keys and the `runs/` and `jobs/` folders.
* Inputs: `runs/<id>/` (`result.json`, the suite and static output files the settings name, a timing log `*.jsonl`), soak folders `<id>/rNN` (not landing runs), `jobs/<run id>.json`, the known-flaky TOML (read with a time limit by the landing daemon's scheduled suite (`KnownFlakyAtCtx`); an entry excuses a failure until its date plus 28 days; one without `approved_by = "owner"` is refused; a ref without the file is an empty list) and the causes-labels TOML (an unknown cause is refused).
* `landing` never fails its caller: exit 0 with every key, null for a figure not found; it keeps the branch figures when the pod part fails and gives a null cause when the list, the diff or the output cannot be read. An empty `--base` or `--head` still classifies, with the branch rule skipped; an unreadable diff with both refs given gives a null cause.
* `report` reads the given ci-logs copy only, reads Linear read only through `internal/linear` (login found from `--root`; without a login or `defect_label` that measure prints "not measured"), and writes only the `--html` file. It filters the defects on `linear_label` plus `defect_label`. Pod times use only the `--scope` family; reds, failures and net tests count every scope. A landing merge joins its run through its second parent only.
* `--json` is by value; text and page are byte for byte the Python's, with its number rules (the median of whole numbers stays whole where it is whole, half to even, Python float forms, a compensated float sum).

## Runs on
Windows, Mac and Linux. The check workflow's `platform` job runs its tests on Windows and Mac, and the Linux job with `-race`.

## Used by
A project's landing, for the figures of a run and the cause of a red one, and its owner's quality report. The tool reads only the project's settings, so it names no project ([principles](principles.md)).

## Touches
The project's clone, read through `git` (the merge history, diffs, and the test functions on the target: one `git grep -h -e ""` of the test folder per commit, matched in Go by `test_definition`; one path on every platform); the local ci-logs copy; Linear, read only ([linear](linear.md): its login and its JSON encoder and decoder). It writes only the file `--html` names. Its tests build their repositories with `internal/gitfixture` ([plan](plan.md)).

## Gotchas
* `report` never syncs the ci-logs copy: `--ci-logs` is required, and `cistore sync` fills it ([cistore](cistore.md)).
* `--html` is overwritten in place, not atomically, with no default folder, and refused with `--json`; the page is stamped with the day it is made even with `--until`.
* Settings load ignores unknown top-level tables, since `factory.toml` is shared with other tools' tables: a `[[downloads]]` written at the top level instead of `[[quality.downloads]]` reads as no downloads and no error rules, with no error.
* `--outcome` of `landing` overrides the result file's, so a caller that knows the outcome need not write `result.json`.
* `landing` exits 2 only for usage or unusable settings; a caller treats any other state as data in the JSON.
* `test_definition` is matched in Go only, over the lines of one `git grep -h -e ""` of the test folder; it is no `git grep -P` pattern and has no fallback.

## Avoid
* A project's name, label, team, path or test wording in the Go code: the project's settings carry them.
* Reading or writing Linear beyond a read-only list, or syncing run records from `report`.
* A cause name outside the eight, in code or settings.

## Removed
None known.

## Quality
* **What matters most:** compatibility with the Python report's figures, text, JSON and page, then reliability: a wrong cause or figure misleads the owner's reading of the landings.
* **Evidence a change needs:** Go tests on records and repositories the test builds, asserting the figures, text and cause of each changed measure or rule; a change to a printed number form is compared with the Python's rules.
