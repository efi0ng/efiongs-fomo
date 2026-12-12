Closes ABC-764

Built at 7969f91f. After it: 5fd2e320 splits `start_import` for the complexity check. No behaviour change.

## What's new (3)
* A held import starts again by itself when the blocker is gone. A failed import never starts again by itself; it waits for you. (invariant, code)
* After a hold, a worker that does not start again is recorded as a failure. You start it. (code)
* A started import shows as running at once. The page no longer waits for the next reading. (code)

## Assumed decisions (0)
None.

## Cost and your checks
* Your checks: none. Preview: none.

## Where to push back (3 points, 1 not fully answered, 2 fixed, 1 without evidence)
3. A log line after a hold names a retry that does not exist. **Not fixed:** the line is only shown in the import detail view, and the next step rewrites it.

Without evidence:

- [Not checked] A hold may be reported twice when two imports meet.

<details><summary>2 fixed points</summary>

1. The hold's log lines promised a retry. **Fixed** (4c278623): they no longer do.
2. An import showed "could not start" while its worker was starting. **Fixed** (4c278623): the start shows as running at once.
</details>

## Quality
* Review at e8c37da: 13 claims, 12 shown; 1 confirmed bug, 2 unconfirmed findings, 3 push-back points.
* Not shown (1):

  | Claim | What was done |
  | --- | --- |
  | The rejection test checks the whole failure note. | It checks only the tag line; left as it is. |
* The fixes were not reviewed again: you chose to reuse the first review.
* Net tests: +7 -0 = 7, 2 over budget.

---
ISSUE: ABC-764
PLAN_TITLE: Importer: an import held back by a rate limit or an open export is never retried until the app restarts
DATE: <the date>
SLUG: abc-764-held-import-retries
HEAD_COMMIT: 5fd2e320
OUTPUT: <the path the session names>
SCREENSHOTS: none
