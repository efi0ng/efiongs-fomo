# fomo-29-team-file progress

Issue: FOMO-29 (The Factory repository names its team: factory.toml and AGENTS.md for FOMO plans)
Branch: `wip/fomo-29-team-file`
Worktree: `../efiongs-fomo-worktrees/fomo-29-team-file` (beside the clone)

## 2026-12-12

* Orchestration started on a CPU dev pod, mode `continue-and-record`, light path, one step (FOMO-30). Worktree made from `origin/main` 868fdff with `git worktree add`; agent identity set with `git config --worktree`.
* Step 1 (FOMO-30) done at `5345307`: `factory.toml` (`linear_team = "FOMO"` only, comments for the absent label and bot keys), `AGENTS.md` (the rules a FOMO plan follows, 42 lines) and the README line saying the repository holds them. Verified by read-only probes: private-word grep of the diff (one expected hit, the dev pod home folder the rules name), `github_app` flags against `--help`, `check.yml` steps against the verification rule, clone config has no user keys while the worktree's has the agent identity, `tomllib` gives `{'linear_team': 'FOMO'}`. Tests: +0 -0 = net 0 (budget 0). Deviations: none.
* Deviation (step 1, found by the branch review): the evidence plan's first probe expected no `/home/` hits, but the step text requires `/home/agent` in `AGENTS.md`; the one hit is that line, and the path is already public in the repository's dev pod tests.
* Branch review (plan challenger, branch mode, at `aec86e1`): 7 points, 1 without evidence. Points 1, 2, 3, 6 and 7 fixed in `682f941` (where the tools run; trailers outside a step; closing before the pull request; the skills' verification rule dropped; no release or causes file); point 4 goes in the PR description; point 5 recorded above. Not reviewed again (prose answering the points).
* Closing: no map; lasting facts in FOMO-29's shipping record. This log is deleted in the next commit.
