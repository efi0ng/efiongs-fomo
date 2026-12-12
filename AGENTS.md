# Agent rules for FOMO plans

For a FOMO plan, each rule here replaces the starting checkout's rule on the same topic; that checkout's own submit, checks, map, release and landing rules do not apply here.

## Start

A session starts in a checkout of the private project that carries the workflow skills, the Linear client and `tools.github_app`, with this repository's clone beside it. Until that checkout installs the workflow package (a later issue, outside this repository), its skills are the older copies under the old names (`linear-factory-*`, the Linear client in `linear-factory-linear`); once it installs the package at a `workflow/vX.Y.Z` tag, they are the `efiongs-fomo-*` skills (the client in `efiongs-fomo-linear`). `tools.github_app` and the Linear client run from the starting checkout's root with that checkout's interpreter (its App and Linear login come from that checkout's settings); `--checkout` takes the worktree's absolute path.

## Team and slugs

Team `FOMO`: lists and creates use `--team FOMO` and no `--label`. A plan's slug is `fomo-<n>-<words>`; when a plan moves to another issue, its old slug is replaced when it is refined.

## Branch and worktree

One branch per plan, `wip/<plan>`, made from the clone with `git worktree add -b wip/<plan> ../efiongs-fomo-worktrees/<plan> origin/main`. On a dev pod the clone and its worktrees sit whole under `/home/agent` (not `/tmp`, `/work`, a symlink or a dot-folder), where the idle guard sees unpushed work. Turn the hooks on in the clone (`git config core.hooksPath .githooks`, with a denylist as `CONTRIBUTING.md` says) and never bypass them. There is no rule to push after every commit.

## Commits

* Identity: `efi0ng-agent-eva[bot] <364180860+efi0ng-agent-eva[bot]@users.noreply.github.com>`, set in the worktree's own configuration: `git config extensions.worktreeConfig true` in the clone, then `git config --worktree user.name ...` and `git config --worktree user.email ...` in the worktree. A plain `git config` would make every commit in the clone agent-eva's.
* Trailers: `Part of FOMO-<step>`; a step's last commit ends with `Completes FOMO-<step>`. A commit never uses a closing word on the plan.
* Push with `python -m tools.github_app push --repo efi0ng/efiongs-fomo --checkout <worktree> --branch <plan branch>`, never as the owner: an approval by whoever pushed last does not count.
* A commit outside a step (the progress log, the closing commit, a fix after the steps) ends with `Part of FOMO-<plan>`.
* The repository is public: nothing private enters a file, a commit message or a path.

## Progress log

`.agent-memories/working/<slug>-progress.md` on the branch. It holds nothing private and names worktrees by relative path. The closing commit deletes it.

## Verification

The `check` workflow reports on every pull request. When `tools/` changed (or always on a push to `main`) it runs, in `tools/`, `go vet ./...`, `go test -race ./...`, `govulncheck`, the cross-compile and the change-file check; when `workflow/` changed, `python -m pytest workflow/tests` and the package change-file check (a change to the installed package adds `workflow/changes/<name>.md`). Always, it runs `sh tools/test/hooks_test.sh`, `sh tools/test/denylist_scan_test.sh`, a secret scan of the full history and a denylist scan of the full history; the last two are the ones a prose commit can fail. Tool source changes carry a change file, as `CONTRIBUTING.md` says.

## Closing

There is no map here: lasting facts go in the plan's Linear issue. The closing commit (it deletes the progress log) goes on the branch before the pull request is opened and readied, so the log never merges into `main`. After the merge, the worktree and the branch are removed from the clone, by whoever next works in the clone if the session has ended (for example a dev pod that went away).

A step of another project's plan whose branch lands here keeps its step key in the branch name, and its merge moves none of that project's issues.

## Landing

One pull request into `main`, opened as a draft with `python -m tools.github_app pr --repo efi0ng/efiongs-fomo --head <plan branch> --title <title> --body-file <file> --draft`. Its description says `Closes FOMO-<plan>` (the command adds no such line). The branch review is the plan challenger in branch mode on the whole branch.

When `check` is green, run `python -m tools.github_app ready --repo efi0ng/efiongs-fomo --number <n> --auto-merge`. Where `gh` is installed, wait for `check` first with `gh pr checks <n> --repo efi0ng/efiongs-fomo --watch` in the background; where it is not (a dev pod), do not wait: the ruleset and auto-merge hold the merge until `check` passes. Then the session sets the plan In Review with the client and stops. The owner's approval merges it, and Linear moves the plan to Done. There is no PR watch here.

A merge with change files (`tools/changes/`, `workflow/changes/`) releases through `release.yml`; a session writes and tags no release, and there is no causes file.
