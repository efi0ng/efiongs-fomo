# Orchestration started (a comment on the plan)

Orchestration started: branch `wip/abc-764-held-import-retries`, worktree `worktrees/abc-764-held-import-retries`, log `.agent-memories/working/abc-764-held-import-retries-progress.md`.
Mode: continue-and-record. 1 step, light path, no spend, no owner check.

# Step done (a comment on the step's issue)

Done at `6a5766df`.
Outcome: the importer's retry reads the failure note fresh, so a held import starts again when its blocker clears.
Tests: +0 -4 = net -4 (budget 0).
Deviations:
* `make_deps` always sets the in-process clock `fixed_clock`. The step assumed the default, which failed ("clock not set").
* `import_job.main` returns the worker's exit status (10 for a rejected file), not 1 as the old `run_import` did. The end-to-end test compares with `0 if status == 0 else EXIT_CODES[outcome]`.
Decisions with no notable effect:
* The new fixture `fake_bank` lives in `test/import_fixtures.py`.
Plan: 1 of 1 steps done. This was the last step.

# Submitted (a comment on the plan)

Submitted: [PR #157](https://github.com/example-org/sample-app/pull/157) at head `5fd2e320`. [ABC-764](https://linear.app/sample-team/issue/ABC-764) Importer: an import held back by a rate limit or an open export is never retried until the app restarts is In Review.
You decide: approve the PR, or say what to change.
Your checks: none. Preview: none.
PR report: <the link the report writer returned>

# Re-submit (a comment on the PR)

Re-submitted at `5fd2e320`.
* `a9701808`: the automatic retry reads the failure note fresh, so an import that really failed is not started again.
* `5fd2e320`: `start_import` is split for the complexity check. No behaviour change.

# Shipping record (a comment on the plan)

Shipping record for [ABC-764](https://linear.app/sample-team/issue/ABC-764) Importer: an import held back by a rate limit or an open export is never retried until the app restarts.
* Steps:
  * [ABC-818](https://linear.app/sample-team/issue/ABC-818) Step 1: `7342dde9`. A held import starts again once its blocker clears; a failed one does not.
* Review: pod review at `e8c37da`: 1 confirmed bug, 2 unconfirmed findings, 2 push-back points. Fixed in `4c278623` and `a9701808`. The fixes were not reviewed again.
* Map: `docs/map/import-queue.md` and `docs/map/importer.md` (steward commits `da6f2ab9`, `7969f91f`). Log deleted.
* Not run: none.
* Follow-ups: none.

# Landed (a comment on the plan)

Landed on `main` as `5d4bf49`, released as `v1.51.2`.
Your checks: none. Worktree and branch removed.
