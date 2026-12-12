## Result

Closing commit `6490c5fe` on `wip/abc-805-bank-test-fixtures`, on top of `bffc96b6`. It deletes the progress log. Nothing was pushed. Linear and the main checkout were not touched. `.agent-memories/` stays: it holds `README.md`.

## Not settled

* `docs/map/import-queue.md`: not edited. Nothing in the diff is under its `paths`. The line on the dry-run no-write test (`test_dry_run.py`) is not added.
* The step 2 handoff, the import files and the fake's `last_cursor`: only one import sentence went on `test-writing`. The cards that "may want a line" (test-suite, import-queue, import-verdict) got none.
* The checker had no `lookup` command at this version. I used the orchestrator's lookup result.

## Checks

* `map-check check`: `map: 0 problem(s)`.
* `map-check coupling --base origin/main`: `map: 0 problem(s)`. Before the commit it listed five uncoupled cards.

## Cards changed

* `docs/map/test-writing.md`:
  * Gotcha: the dry-run tests request `real_clock` and pass its settings without `TZ`.
  * Gotcha: tests that measure the queue's size read it through `queue_probe`; "imported" is proved on the real database in one import test.
  * Quality: an unscripted `FakeBank` call fails. The bank for a test is hermetic.
* `docs/map/static-checks.md`: Quality invariant: the `real-bank-tests` baseline only falls, and only the owner raises a count (owner, 2026-12-05, ABC-805).
* `docs/map/import-scope.md`:
  * The environment invariant includes `TZ` and `LC_ALL`.
  * Gotcha: the scope's file reads are NUL-delimited (`-z`). A pairing failure ends in a full scope.
  * Gotcha: `run_scope(clock=)` exists. One real end-to-end run remains.
* `docs/map/deploy.md`: the launcher check runs `stat` through the script's own shell; any failure counts as no launcher. The `ops` tests take about 17 s, with refusals on a strict `FakeBank`.
* `docs/map/test-suite.md`: "Bank in tests" line: 49 test files, each alone, 1,158 s to 290.9 s; the 11 heaviest, 946 s to 104.2 s (2026-12-05).
* `docs/map/static-check-rules.md`, `docs/map/production.md`, `docs/map/accounts.md`: no edit; named in the commit as `Card-checked:`. Their text already matches the code.

## Entries deleted

None. The executor had already replaced the old `test-writing` line "Real-bank tests share one set-up per module and write nothing...".

## Logs of other plans

None.
