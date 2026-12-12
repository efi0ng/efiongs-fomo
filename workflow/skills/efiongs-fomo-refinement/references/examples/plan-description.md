Plan slug: abc-819-quality-report
Purpose: see from the quality report whether test growth tracks the work landed, so a slower suite is explained, not guessed at. Serves "fast without large quality loss".
Shipping: light

## Problem

* The quality report (`python -m tools.quality_baseline`) shows suite time per merge. It shows neither tests run nor work landed.
* The suite went from about 110 s (22 Nov) to about 230 s (5 Dec). The report cannot say whether that is more tests or slower tests.
* Owner, 2026-12-05: "we want to see if the changes made recently have slowed the growth of tests."

## Done when

* The report prints the per-day table and a tests-per-run column.
* A test feeds it a small fixed history.
* `--html FILE` writes the page.

## Decisions

Owner, 2026-12-05:

* The report gets no server from this plan. Serving is settled in [ABC-728](https://linear.app/sample-team/issue/ABC-728/reports-readable-in-every-harness-claude-artifacts-off-in-dev-tabs) (Reports readable in every harness).
* The report stays in Python. The Go port is a later plan.

Agent (the side each served):

1. You see tests on master by day, counted the same way as measure 1. Decided: one pattern, `diffs.TEST_DEF`. Checked: 1,958 (23 Nov), 3,591 (30 Nov), 3,776 (5 Dec). Quality: a looser pattern gives 3,813 and a stricter 2,344.
2. You see no "outside plans" column. Decided: dropped; it is 0 by construction. Checked: `Land` net 1,818, other commits 0 (23 Nov to 5 Dec). Cost.
3. Day figures keep the dates they have. Decided: no new clock, so existing `--until` output does not change. A run near midnight may sit a day from its merge; the table says so. Cost.
4. You can compare time per test only within one host. Decided: summed test-seconds over tests run; `host` and `workers` shown. Quality.
5. Each period row says how many runs its medians come from. Decided: green merges of the `--scope` family only; none prints `-`. Cost.
6. The page has three charts of one unit each. Decided: not one chart with three axes. Quality; cost: three charts.
7. No catching tests, no money, no owner setup. Shipping is light.

+++ Impact scan

(the scanner's return, unchanged)

+++

+++ Agent notes

* Code: `tools/quality_baseline/` (`measures.py`, `render.py`, `reader.py`). Card: `docs/map/quality-measures.md`.
* Harness-agnostic; runs on macOS, Windows and Linux.

+++
