# Agent rules for FOMO plans

A FOMO plan runs wholly from this clone: the Factory's rules here are the plan's rules, and no other project's quality profile, principles, submit, checks, map, release or landing rules apply. They are the [quality profile](docs/map/quality-profile.md) and [principles](docs/map/principles.md).

## Start

A session may start in this clone with `.fomo-bin/fomo fomo-agents run claude` (a clone without `.fomo-bin/fomo` first runs the published first-download script, as [A fresh machine](cmd/fomo-agents/README.md#a-fresh-machine) says). A FOMO plan runs wholly from this clone: `plan new`, `plan submit` and `review run` take no `--settings-from`, the Linear client runs from the clone, `.fomo-bin/fomo progress` runs from the clone's root with `--checkout <worktree>` (the worktree's absolute path), and a pod starts from the clone (`dev-pod up` or `dev-pod target session`, with the pod settings in `dev-pod.toml`). A fresh machine with no other checkout writes its dev-pod machine file by hand, in the form [The machine file](cmd/dev-pod/README.md#the-machine-file) shows, naming every `[files]` alias `dev-pod.toml` lists and a `[report]` login (see that file's header). The Factory's commands read the Factory's own secrets folder and need no `SECRETS_FILES`; a clone on a developer's machine names its identity there in its own `.env`, one line `FOMO_IDENTITY=agent-eva`, which git ignores ([A checkout's identity](CONTRIBUTING.md#a-checkouts-identity)); where a machine's shell sets it for another project, run them with it unset (`env -u SECRETS_FILES .fomo-bin/fomo ...`). The launcher is the clone's: a worktree may have no `.fomo-bin`, so from a worktree run `<clone>/.fomo-bin/fomo ...` (from inside the worktree that is `../../efiongs-fomo/.fomo-bin/fomo`, with the clone in its usual folder).

## Team and slugs

Team `FOMO`: lists and creates use `--team FOMO` and no `--label`. A plan's slug is `fomo-<n>-<words>`; when a plan moves to another issue, its old slug is replaced when it is refined.

## Branch and worktree

One branch per plan, `wip/<plan>`, made from the clone with `.fomo-bin/fomo plan new <plan>`: it makes `../efiongs-fomo-worktrees/<plan>` from `origin/main` and sets the worktree's push to go as the App, so a plain `git push` works. On a dev pod the clone and its worktrees sit whole under `/home/agent` (not `/tmp`, `/work`, a symlink or a dot-folder), where the idle guard sees unpushed work. Turn the hooks on in the clone (`.fomo-bin/fomo hooks on`, with the launcher and a denylist as `CONTRIBUTING.md` says) and never bypass them. A worktree made before this, whose push helper (`git config --worktree --get-regexp credential`) names another checkout, is made again with the clone's `plan new <plan>`, which carries on from the pushed branch. There is no rule to push after every commit.

## Language

The Factory's code is Go: `efiongs-fomo` holds no Python file (its `check` refuses one), so a plan never proposes Python here ([principles](docs/map/principles.md)). The pod image has no Python: use Go, Perl or the edit tool for scratch work too.

## Commits

* Identity: `efi0ng-agent-eva[bot] <364180860+efi0ng-agent-eva[bot]@users.noreply.github.com>`, set in the worktree's own configuration: `git config extensions.worktreeConfig true` in the clone, then `git config --worktree user.name ...` and `git config --worktree user.email ...` in the worktree. A plain `git config` would make every commit in the clone agent-eva's.
* Trailers: `Part of FOMO-<step>`; a step's last commit ends with `Completes FOMO-<step>`. A commit never uses a closing word on the plan.
* Push with a plain `git push` from the worktree: `plan new` made it push as the App, never as the owner (an approval by whoever pushed last does not count).
* A commit outside a step (the closing commit, a fix after the steps) ends with `Part of FOMO-<plan>`.
* The repository is public: nothing private enters a file, a commit message or a path.

## Progress log

The log goes where the skills say, never on the branch. Where they name the project's progress command, it is this clone's `.fomo-bin/fomo progress`, run from the clone's root with `--checkout <worktree>`; `--checkout` takes the worktree's absolute path. It holds nothing private and names worktrees by relative path.

## Verification

The checks, the test levels and what only the owner checks are on the [quality profile](docs/map/quality-profile.md). Tool source changes carry a change file, as `CONTRIBUTING.md` says.

## Closing

Lasting facts go on the cards in `docs/map/`. The map steward closes the plan on its branch; then `go run ./cmd/map-check check` and `go run ./cmd/map-check coupling --base origin/main` pass, and a card a change leaves unedited is named in a `Card-checked: docs/map/<card>.md` line. Only the map caretaker's commits carry `Card-reviewed:`. The closing commit goes on the branch before the pull request is readied. After the merge, the worktree and the branch are removed from the clone, by whoever next works in the clone if the session has ended (for example a dev pod that went away). That same person fast-forwards the clone's `main`, since the Monitor reads `factory.toml` from it.

A step of another project's plan whose branch lands here keeps its step key in the branch name and is submitted with `plan submit` like any branch: its `Closes` line names the step's issue (never the plan's), so the merge closes the step and moves nothing else. Before `ready`, that branch updates the cards for the paths it changes, or names them in a `Card-checked:` line.

## Landing

One pull request into `main`, from the worktree, with the clone's launcher: `<clone>/.fomo-bin/fomo plan submit <plan> --draft [--review-file <file>]`. It pushes, opens the draft and writes `Closes FOMO-<plan>` itself. Before it, the review run at Shipping ([recipe](docs/review-run.md), settings `review.toml`): a branch that changes any code, deletions included, gets the pod review through `<clone>/.fomo-bin/fomo review run` (`review ask` on a machine with no pool login), and the plan challenger in branch mode runs only where it does not run: for a prose-only branch, or when it prints `review: not run`.

When the draft's check (`check (draft)`) is green, run the same command without `--draft`: it marks the pull request ready and turns on auto-merge, and refuses a review file that does not quote each card invariant the branch adds or changes in its section `Invariants, as on the cards`. Where `gh` is installed, wait for `check` first with `gh pr checks <n> --repo efi0ng/efiongs-fomo --watch` in the background; where it is not (a dev pod), do not wait: the ruleset and auto-merge hold the merge until `check` passes. Then the session sets the plan In Review with the client and stops. The owner's approval merges it (the exceptions, a pure pin PR in `efiongs-fomo-agents` and the map caretaker's pull request, are on the [quality profile](docs/map/quality-profile.md)), and Linear moves the plan to Done. There is no PR watch here.

A merge with change files releases through `release.yml`; a session writes and tags no release, and there is no causes file.
