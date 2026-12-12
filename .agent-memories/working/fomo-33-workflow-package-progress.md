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
