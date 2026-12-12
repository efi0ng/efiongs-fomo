1. Change: use one count rule for "tests on main" and measure 1. `git grep -c 'def test_'` gives 3,813; measure 1's line-start pattern gives 3,776.
   - Evidence: e31a46d0, `diffs.TEST_DEF`; the 37 extra lines are `def test_` inside strings in `test/test_check_test_times.py` and `test/test_conventions.py`.
2. Change: show the period's change on main beside the period's `Merge` net, so a wrong pattern or day boundary shows as a gap.
   - Evidence: both read the same first-parent commits (`measures.weekly`, `plans`).
3. Question: which clock dates a day? Name one for merges (committer date `%cs`), runs (run id prefix) and the last commit of a day.
   - Evidence: the three sources use three clocks today; a per-day table shows the gap near midnight.
4. Change: take time per test from summed test-seconds (`run_time`: `call_s + fixture_s`), and show how many runs each median comes from; hide a median under a stated minimum.
   - Evidence: `measures.build` filters by scope family, not by host; `check_test_times` compares within one host.
5. Change: three small charts, one unit each, instead of one chart with three axes. Say whether `--html` overwrites a file and whether a path inside the worktree is refused.
   - Evidence: "Avoid: storing results" in `docs/map/quality-measures.md`.

Not checked: how often recent merges ran under `full` scope; the `ci-logs` copy was not read.
