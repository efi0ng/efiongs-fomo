## Result

Complete. ABC-607 (`abc-607-pinned-snapshot-drives-import`), round-5 remediation of findings c49 to c54: one rule for each area fixes them. Each finding has red-then-green evidence. The targeted tests and both map checks pass.

## Eligibility

Eligible. Five reviews left two areas incompletely fixed (chains c2 to c17, c18 to c35, c12 to c21, c20 to c33, c34 to c45 to c52, and others). The path you gave was concrete: one rule for each area, not a check for each finding. I followed it.

## Commits

* `58a16a0f` "Review 5: one rule per area (pinned snapshot; a result counts only when valid, the exit status's, of the pins and fitting its figures)". It ends `Part of ABC-607`. Not pushed. Static checks not run.
* Inherited: none.

## What's new

* An import reads the snapshot it pinned. `pin_snapshot` pins the snapshot once, before the scope. The scope and the local merge use `job.snapshot_id`, never the moving "latest" pointer. With no pin the scope is `full`. A source that moved off the pin stops before any write (c49).
* An uncovered path makes the scope `full` for every key, not only for `none` (c54).
* One function, `importer.uncounted`, decides whether a worker's result counts (c50 to c53):
  * The result's outcome must equal the exit status's outcome.
  * `snapshot_id` must be the pinned snapshot, and `target` the pinned ledger. A retry after the ledger moved may differ.
  * Each outcome needs its figures: parse, validate and write exit codes, and a row count for an import.
  * A green claim that does not count becomes `result_unreadable`. A red outcome stays red.
* A test counts as passed on a rerun only when the rerun's `-rA` summary names it `PASSED` (c50). Both reruns now print `-rA`.

## Decisions with no notable effect

None.

## Verification

Each finding is shown red with its fix reverted, then green. Script: `revert_check.py <cNN>` (scratchpad). It restores the file byte for byte.

| Finding | Fix reverted | Reverted | Restored |
|---|---|---|---|
| c49 | `pin_snapshot` call removed | 1 failed | 1 passed |
| c50 | rc 0 treats every id as passed | 3 failed | 6 passed |
| c51 | `rerun_rc` check off | 3 failed | 31 passed |
| c52 | figures only for greens | 9 failed | 28 passed |
| c53 | binding only for `verified` | 6 failed | 28 passed |
| c54 | `covered` made the identity | 3 failed | 3 passed |

Final runs, each file alone: `test_importer.py` 221 passed, `test_import_results.py` 38, `test_import.py` 80, `test_import_scope.py` 30, `test_known_flaky.py` 39, `test_scheduler_scheduled.py` 33, `test_scheduler.py` 28, `test_import_local.py` 34, `test_worker_start.py` 4, `test_import_starts.py` 7, `test_import_cli.py` 19.

* `map-check check`: `map: 0 problem(s)`.
* `map-check coupling --base origin/main`: exit 0, no output.
* Real pytest prints `PASSED test_x.py::test_a` with `-rA`.

Unproven gates: none.

## Deviations

* `target` is not strict on an import retry after the ledger moved: the worker's target is then the moved ledger. `Pins.retry` allows it only then. Verify-only and scheduled runs stay strict.
* `validate_red` accepts `validate_rc` -1, because `worker.sh` writes -1 when there is no timing log.
* A moved snapshot shows as outcome `stopped` ("not the pinned snapshot"), through `snapshot_refusal`. There is no new outcome.
* I wrote the catching-test cases into the existing test files, not as a separate file.

## Map handoff

Cards for the steward:
* `docs/map/import-queue.md`: "One snapshot, pinned once"; "One rule decides whether a worker's result counts"; the `PASSED` rerun rule; the uncovered rule in the scope bullet.
* `docs/map/scheduler.md`: the verdict rule now points to `uncounted`.

## Proposed invariants:

* `import-queue`: every green claim and scheduler verdict goes through `importer.uncounted`. Evidence: `tools/record_after.py:record_run`.
* `import-queue`: no import step names `job.latest` as the snapshot to merge or scope; only `job.snapshot_id`. Evidence: the c49 test.
* `import-queue`: a test passes on a rerun only when the `-rA` summary names it `PASSED`. Evidence: the c50 tests.
