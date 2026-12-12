Closes ABC-830

## What's new (1)
* A plan slug with any team key of one to five letters now names its issue. Before, only `abc` did. (code)

## Assumed decisions (0)
None.

## Cost and your checks
* Your checks: none. Preview: none.

## Where to push back (0 points)
None.

## Quality
* Review: not run (quick fix).
* Proof: `python -m pytest -q test/test_pr_queue.py test/test_github_app.py`: 116 passed. `map-check coupling --base origin/main`: 0 problems.
* Net tests: +7 -0 = 7.
