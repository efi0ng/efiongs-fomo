# Progress: fomo-33-workflow-package

Issue: FOMO-33 (The Factory repository takes its lasting layout and publishes the workflow package efiongs-fomo)
Branch: wip/fomo-33-workflow-package
Worktree: ../efiongs-fomo-worktrees/fomo-33-workflow-package (beside the clone)
Mode: continue-and-record. Path: light, no spend. Steps: 4.

## 2026-12-12

* Orchestration started from main at cb88966 on a CPU dev pod.

### Step 1 (FOMO-34): Go module under tools/ — 3e5994f, 45888ea

* Effect: the module is `github.com/efi0ng/efiongs-fomo/tools` under `tools/`; `release build --suite TAG` stamps a shared `internal/suite.Version`; `changecheck --root tools` reads the merge base's `tools/`; workflows, shell tests and docs follow; one PATCH change file per tool; Go fixtures lost private keys.
* Verified: `go vet`, `go test ./...` (32 ok; no `-race`, no gcc on the pod: `check` runs it), govulncheck clean, cross-compile 3 targets, release build with tag v0.20990101.0 gives all 9 `--version` lines ending `(efiongs-fomo v0.20990101.0)`, plain build `(devel)`; changecheck 0 problems, 1 with a file removed; prepare probe in a scratch clone; key grep clean; root listing is the layout plus this log.
* Tests: +3 -2 = net 1 (budget 4).
* Deviations: `--root` is the module folder with `git diff --relative` in place of changing `addedChangeFiles`; `release build` requires `--suite`.
* Constraint for later steps: `check.yml` now runs Go steps in `tools/`; Step 2 adds the Python job and path gating.
* Small fault found: `tools/test/hooks_test.sh` reads the machine's global `aft.denylist`, so 2 trials fail on a pod that has one; fix after the steps.

### Step 2 (FOMO-35): skills and agents in workflow/ — 93716ac, 259b0f5

* Copied from the shared-skills repository at copy commit 157942c: ten skills and eight agents, renamed `efiongs-fomo-*`, scrubbed for a made-up sample project ("Tally", team `ABC`) before the first `workflow/` commit; client cache `efiongs-fomo-linear`, pages settings `efiongs-fomo-pages.toml`; map skill's pin route via a PR here. Tests moved to `workflow/tests/` (`linear/`, `map/`). `check` stays one job named `check`; `.github/scripts/changed-paths.sh` gates Go on `tools/` and Python on `workflow/`; scans and hook tests always run. Freeze commit a8871dd pushed to the shared-skills repository's main.
* Verified: both done-when greps empty; denylist terms match nothing under `workflow/`; `pytest workflow/tests` 256 passed; header test 10 skills + 8 agents; shared repo `tests/` 269 passed on a8871dd; hooks test 15 ok with global config isolated; gating simulated for docs-only, workflow, tools, no-base push, check.yml change.
* Tests: +1 -0 = net 1 (budget 1).
* Deviations: three private card examples (not two) replaced by one `sample-card.md`; most examples' stories rewritten, forms kept; `.pi/`, `.claude/` mentions reworded.
* For Step 3: agent bodies still carry `mode`, `model`, `permission` frontmatter; adapters should own them. Header test globs `adapters/**/*.md` and requires `description`. Bodies name skills as `efiongs-fomo-<skill>` + inner path and `<efiongs-fomo-map>` placeholders; adapters must say where skills live. `deny-paths.ts` is a PI extension inside the linear skill.
* Follow-up: the PM skill needs `herdr-desktop`, which stays private; not in the package.
