ABC-820 (Step 1): evidence plan

Claims:
1. Tests are counted by `diffs.TEST_DEF`, not plain `^def test_`.
2. A period's count is taken at its last first-parent commit by `%cs`; outside plans is the change minus the `Merge` net.
3. Rows show plans, added, removed, net, medians, ms/test.
4. ms/test is (call + set-up) seconds over tests run; teardown is not counted.
5. Only scheduled runs with outcome `verified` feed the medians.
6. Existing `--json` keys keep their values.
Level: in-process for all.
Expected from: decisions 3, 6 and 7; the hand-built logs; git's own count.
Must catch: claim 1 (a wrong count), claim 5 (a trial in the medians).
Not tested on purpose: the `scheduled/` sync; the midnight split.
Test budget: 6 in-process.
Retires: None.
Probes:
- List a real `scheduled/<id>/` and quote its keys.
- Run the real command: 1,958 (23 Nov), 3,591 (30 Nov), 3,776 (5 Dec).
- `--json --until 2026-12-04` on main and on the branch, diffed: added keys only.

Fix in the steps:
- Decision 3: "a `def test_` at the start of a line" counts 2,344; say "`TEST_DEF`'s rule".
- Step 1: add the `scheduled` filter (trials, `attempts/`, runs before 40a43e41 with no key).
- Step 1: pick each period's last commit by `%cs`, not `git log --until`.

For the owner:
- Retires: None.
- Spend caps: None.
- Steps to split or add: None.
- Catching tests: None.

Not checked: the real `scheduled/` folder (permission denied).
