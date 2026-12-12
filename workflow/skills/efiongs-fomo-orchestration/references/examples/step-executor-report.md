## Result

Done. ABC-809 "Step 2: Import core tests on the kit": the three import test files use the kit. Decisions run on the scripted bank. Four runs (five test ids) keep the real database, one per path.

## Commit

`6a5766df` on `wip/abc-805-bank-test-fixtures`: "Move the importer's decision tests to the scripted bank, one real run per path". It ends `Completes ABC-809`. Not pushed. No product code changed.

## What's new

* The three files take 15.7 s together, not 336 s. The import tests no longer open a database. The new fixture `fake_bank` gives a scripted bank, a work folder and an API key.
* An import that did not write is never "imported" on the fake. `FakeWorker` takes a `FakeBank` as source, and its write moves `last_cursor`.
* Four tests ask for the real database (`real_db`): `test_one_import_from_upload_to_report[0-imported-0]` and `[10-rejected-1]`, `test_a_file_that_changed_since_the_upload_stops_before_any_write`, and the Windows path test.
* Four tests are retired (the step's `Retires:`). Their claims are asserted in the two kept end-to-end ids, under `imported` or `else`.
* `make_deps` always sets an in-process clock. The old default read the system clock, which differs between runs.

## Decisions with no notable effect

* `fake_bank` lives in `test/import_fixtures.py`, beside the other import fixtures.

## Verification

* Time of each file alone (`-m "not environment"`, summed setup and call from the timing log):
  * `test_import.py`: 235 s before, 13.8 s now (54 tests, slowest call 2.75 s).
  * `test_import_cards.py`: 62 s before, 1.16 s now (15 tests).
  * `test_import_providers.py`: 39 s before, 0.70 s now (10 tests).
* `python -m tools.check_test_times latest`: `timing gate (report only): passed`. No call is over 3 s.
* Node ids, `--collect-only -n 0` on the 3 files: 83 before, 79 now. The diff removes exactly the four retired ids.
* The tests that cover the change are the three files themselves. Their direct callers also pass: `test_import_scope`, `_results`, `_starts`, `_preflight`, `test_ci_logs`, `test_worker_logs`, `test_bank_merge` (143 passed in 26.6 s), and `test_import_cli.py` plus `test_import_scope.py` with `-k "windows or merge or scope"` (37 passed in 15.7 s).
* Must catch (a), a worker that does not write: outcome `unconfirmed`, status 1, "NOT imported: ... the ledger has no new rows".
* Must catch (d), the rejected end-to-end: `result["cause"] == ["unclassified", "no rule matched"]` on the real database.

## Tests

Tests: +0 -4 = net -4 (budget 0)

The four are the named retirements. No test was added or renamed.

## Probes

* Claim: the four kept tests reach every query form the code uses. Assertion: a temporary wrapper logs each form. Result: all 21 forms seen, none uncovered; deleted.
* Claim: a worker that ran without writing is never "imported" on the fake. Assertion: outcome and status. Result: `unconfirmed`, status 1; deleted.

## Screenshots

None.

## Deviations

* `make_deps` now always sets the in-process clock `fixed_clock`; the step assumed the default. The default failed to `real` ("clock not set"). The imported end-to-end still runs the real scope forms through `import_job.main`.
* `import_job.main` returns the worker's exit status (10 for a rejected file); the old `run_import` returned 1. The end-to-end compares with `0 if status == 0 else EXIT_CODES[outcome]`.

## Defects

* None in the plan's code.
* Outside it, not fixed: the other `ScriptedBank` users in `test_import_scope` still open the database inline. The fix looks small and low-risk, and needs no owner decision.

## Map handoff

No card behaviour changed (tests only). These cards may want a line:
* `docs/map/test-suite.md` and `docs/map/test-writing.md`: the import files are on the kit, with four real-database tests.
* The import-queue and import-verdict cards: "imported" is proved on the real database only in `test_one_import_from_upload_to_report[0-imported-0]`.

## Proposed invariants:

None.
