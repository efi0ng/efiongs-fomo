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

### Step 3 (FOMO-36): harness adapters and the install — 634d605, a84ae81, ef57fbc, da8a67f

* Effect: bodies in `workflow/agents/` keep only `description`; 24 adapters in `workflow/adapters/{claude,pi,opencode}/` (no `model`) say read and follow `.skillshare/agents/<name>.md` and where the skills are. Adapters reach `.<harness>/agents/` through a Skillshare extra (copy), with the agent sync excluded, so a body is never overwritten. Orchestration and refinement gained "Starting a subagent". `docs/joining.md` has the install and update section. Bundled paths made relative (the `../../` links Skillshare's audit flagged HIGH are gone). Root `.gitignore` for `__pycache__`; 15 tracked `.pyc` files removed.
* Clean-install trial (Skillshare 0.38.2, fresh HOME, no GitHub credentials, global git config off, empty `git init` project), `REF=wip/fomo-33-workflow-package`:
  `skillshare init -p --targets claude`;
  `skillshare install github.com/efi0ng/efiongs-fomo/workflow/skills --branch REF --kind skill -p --all`;
  `skillshare install github.com/efi0ng/efiongs-fomo/workflow/agents --branch REF --kind agent -p --all`;
  per harness H in claude, pi, opencode (after the first: `skillshare target add H -p`):
  `skillshare install github.com/efi0ng/efiongs-fomo/workflow/adapters/H --branch REF --kind agent -p --all --into H --force`;
  `skillshare target H --add-agent-exclude "*" -p`;
  `skillshare extras init H-agents -p --source .skillshare/agents/H --target .H/agents --mode copy --no-tui`;
  `skillshare sync -p`; `skillshare sync extras -p`.
  Files: `.skillshare/skills/` 10 skills; `.skillshare/agents/` 8 bodies plus `claude/`, `pi/`, `opencode/` with 8 adapters each; `.claude/skills`, `.pi/skills`, `.opencode/skills` 10 links each; `.claude/agents`, `.pi/agents`, `.opencode/agents` 8 adapter files each. Check script: each harness 10 skills, 8 agents, headers parse, body paths exist, bodies are bodies, relative paths resolve; PI-only install also complete. Update from 634d605 to the tip kept an edited adapter.
* Tests: +2 -0 = net 2 (budget 2); `workflow/tests` 284 passed.
* Deviations: the subagent section went to refinement and orchestration only (quick-fix and PM start no subagents); adapters delivered by a Skillshare extra; adapter installs need `--force`; two commits carry `Completes FOMO-36`.
* For Step 4: Skillshare audit shows 1 HIGH in `efiongs-fomo-pages` (unexamined); PI's `pi-subagents` tool name unverified; `docs/joining.md` placeholder `workflow/vX.Y.Z`.

### Step 4 (FOMO-37): check-setup, joining guide, package release line — 7c9ec8e

* Effect: `check-setup --team KEY [--label LABEL]` in the Linear client (read only, names only, exit 1 naming what is missing); `docs/joining.md` finished; `workflow/templates/` sample `AGENTS.md` and `factory.toml`; `release.yml` and `internal/release` gain the package line (`prepare-package`: `workflow/changes/*.md` raise the highest `workflow/v*` tag, write `workflow/CHANGELOG.md`, annotated tag `workflow/vX.Y.Z`, no GitHub Release) in the same release job as the tools, scanned together, one atomic push; `workflow/changes/fomo-33-workflow-package.md` MINOR (first tag `workflow/v0.1.0`); README, AGENTS, CONTRIBUTING updated.
* Verified: go vet, cross-compile, govulncheck clean, changecheck 0 problems, `go test ./...` exit 0 (32 ok, run by the orchestrator at 7c9ec8e), shell tests pass, pytest `workflow/tests` 288 passed, gitleaks full history clean, YAML parses. Trial install (claude, pi) at 7c9ec8e with the documented commands; the installed client's `check-setup --team FOMO` exit 0 (all statuses and the three labels present); with a missing label exit 1. Stand-in missing-label exit 1.
* Tests: +6 -0 = net 6 (budget 6).
* Deviations: the package line runs in the existing release job (two jobs would race on the release commit's own push).
* Skillshare audit: HIGH in pages (`subprocess.run` with a list, no shell) and brief-to-issue (names Claude Design) are false positives; nothing changed. `pi-subagents` 0.90.0 confirms the `subagent` tool with `agent`.

### Small fix outside the steps — 7a86b93

* `tools/test/hooks_test.sh` isolates the machine's global and system git config; before: 2 trials failed on this pod; after: 15 ok.
