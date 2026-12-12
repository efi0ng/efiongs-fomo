# A Backlog issue

Title: gitleaks sweeps the whole history on a schedule

## Why

* At `ca6421bb`, every submit scans the whole history of every ref in the checkout (owner, 2026-12-06: unnecessary on every merge).
* New commits are already scanned before they can merge: by the pre-push hook, and by this check.
* History already on `main` was scanned when it was pushed. A second scan on every submit finds nothing new.

## Proposed

1. The static check scans the commits not on its target (`origin/<target>..HEAD`).
2. A whole-history sweep runs on a schedule and files an issue when it finds something.
3. A finding is never baselined: a leak stops the submit and goes to the owner.

## Open

* For the owner: this narrows a safety check, so it needs your permission.
* For refinement: how often the sweep runs.
* Not known: how long the whole-history scan takes today. [ABC-399](https://linear.app/sample-team/issue/ABC-399) (Trial: run one agent session on a rented Linux machine) measures it.

## Done when

* A submit reads only the branch's commits: a planted fake secret in an older commit is not found, in a branch commit it is found.
* The scheduled sweep finds the planted secret in the older commit.
* The `static-checks` card says where each scan runs.

## Not in this issue

* Where gitleaks runs: [ABC-656](https://linear.app/sample-team/issue/ABC-656) (gitleaks, pip-audit and govulncheck run wherever submit runs).
* The pre-push hook: unchanged.

+++ Agent notes

* The merge job skips the check.
* `Check.scoped(target, draft)` in `tools/static_checks/checks.py` already takes arguments that depend on the target: add the range there.

+++
