**Result:** completed. [ABC-764](https://linear.app/sample-team/issue/ABC-764) Importer: an import held back by a rate limit or an open export is never retried until the app restarts landed as `5d4bf49` on `main`, released as `v1.51.2`.

**Steps**
* [ABC-818](https://linear.app/sample-team/issue/ABC-818) Step 1: `7342dde9`. A held import starts again once its blocker clears; a failed one does not.
  * net: +5 -0 = 5 (budget 3 Go functions, 8 rows, 2 pytest cases). Over by two: one claim of the evidence plan each.

**Deviations:** none. The step's open choices are in its comment.

**Fixed in the run**
* The review's confirmed bug and its push-back points: `4c278623`, `a9701808`.
* `5fd2e320`: `start_import` split for the complexity check.
* Issues filed for what lies outside the plan: none.

**Waiting on you:** nothing. The plan is Done.

**Closed:** steward commits `da6f2ab9` and `7969f91f`; worktree and branch removed.

This is the point to review the whole run.
