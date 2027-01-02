---
paths:
  - cmd/plan
  - internal/githubapp
  - internal/planconf
  - internal/planworktree
  - internal/plansubmit
  - internal/gitfixture
---
# plan

## What it is
The tool that makes a plan's worktree and submits its plan, for any project, from the project's own `factory.toml`. Nothing about a project is in the code: every project fact is in the `[plan]` table (`internal/planconf`).

* `plan new <plan> [--settings-from CHECKOUT]`: makes `<worktrees>/<plan>` on `wip/<plan>` from `origin/<base>`, fetched first so an old clone does not start from a stale base (or from the pushed branch when it has work the base lacks, never rebased); it refuses, before making anything, when origin cannot be asked or `<settings>/.fomo-bin/fomo` is missing, copies the `[[plan.copy]]` entries, writes a `.env` of the per-place keys, the secrets-file pointers, the data key and `FOMO_IDENTITY` (when the settings checkout has one; with no key table it still copies the pointers and `FOMO_IDENTITY` from the main `.env`, and writes no `.env` when the main one holds no pointer), and sets the worktree's push to go as the App. Prints the path (`internal/planworktree`).
* When the main checkout's `factory.toml` has a `[hooks]` table, `new` first runs `<main>/.fomo-bin/fomo hooks on` ([hooks](hooks.md)) and makes nothing when that is refused or the launcher is missing; its words go to stderr.
* `plan submit <plan> [--target B] [--review-file F] [--draft] [--settings-from CHECKOUT]`: refuses a bad slug, a dirty tree or a tree not on `wip/<plan>`; fetches `origin/<target>`; (final only) refuses an invariant the branch adds or changes that the review file does not quote; runs the `[[plan.submit]]` commands in order; (final only, with commits to push) takes an open draft out of draft; pushes as the App; opens or updates the PR (`internal/plansubmit`, `internal/githubapp`). `--target` defaults to `[plan] base`.
* Main-checkout warning: after its fetch, `new` and `submit` print to stderr, last, what the project's main checkout holds that no plan should leave there: changed or untracked files (named), commits not on `origin/<base>`, another branch or a detached head. It never blocks, never changes the exit code and writes nothing in the checkout (`internal/planworktree/maincheck.go`, `WarnMainCheckout`; `MainCheckout` finds the checkout). It names a rename's both paths, prints a path with control characters quoted, leaves out registered worktrees nested in the checkout, and runs git without optional locks, fsmonitor or the untracked cache. When only the history comparison fails it prints the other findings and one line saying so; otherwise a check that cannot run prints one `could not be checked` line. A run refused before its fetch prints none.
* `plan --version`: `plan v<version> (efiongs-fomo <suite>)`.
* `plan credential`: git's credential helper, answering with the App's token for one repository (`internal/githubapp`). The App's client id, key file and owner login (`githubapp.LoadSettings`, `settings.go`) come through the Factory's one lookup ([factory folders](factory-folders.md)).
* `plan runs [--branch B | --commit C] [--repo OWNER/NAME] [--lines N] [--settings-from CHECKOUT]` (`cmd/plan/runs.go`, `internal/githubapp/actions.go`): the 10 newest GitHub Actions runs of a branch (the current one by default) or a commit, each with its status or conclusion; under one that failed, or has a failed job while still going, each failed job, its failed step and the last 40 lines of that step's log. It only reads, with a token of `actions: read` and `metadata: read` (`ActionsRead`), and exits 0 whatever the runs' results. A dev pod has no `gh`: this is how a session there reads its runs.
* `plan as-app --repo OWNER/NAME [--allow NAME=LEVEL]... [--settings-from CHECKOUT] -- PROGRAM ARGS` (`cmd/plan/asapp.go`): runs a program as the identity's GitHub App, so `gh` works as the App from any folder. The App is the one `githubapp.LoadSettings` finds for `--settings-from`, else the current folder (a `--settings-from` that is not a folder is refused), so an App other than the one the identity's own files name is refused before GitHub is asked ([factory folders](factory-folders.md)). The token is for that repository only, with `ReadWrite` (comment on issues and pull requests, approve one, read the code) plus each `--allow` (`read`, `write` or `admin`; it only adds, never lowers; for example `contents=write` to turn on auto-merge). `--allow` can also name an organization permission, which is not limited to the repository. The program is found before anything is asked, then starts through `internal/startproc` in the current folder with the caller's input and output. Its environment is the caller's with `GH_TOKEN`, `GITHUB_TOKEN`, `GH_REPO` and `GH_HOST` (github.com) replaced in every spelling the system takes as the same name, and without `GH_ENTERPRISE_TOKEN`, `GITHUB_ENTERPRISE_TOKEN` and `GITHUB_AGENT_APP_KEY_FILE`; `as-app` never prints the token. One line on stderr, `plan as-app: running as <App login> on <OWNER/NAME>`, comes before the start, so a program that then fails to start still has it. The exit code is the program's; a refusal exits 1 and a wrong command line 2, each with a line that begins `plan as-app:`. A `git push` inside the program is not covered: git keeps the sign-in of its own checkout.
* `internal/githubapp` also serves the landing daemon and `landing watch` ([landing](landing.md)): a commit's statuses (`Statuses`, with `ID` and `CreatedAt`; `StatusRead`, `WatchRead`) and `PostStatus` (description cut at 140 characters; `StatusWrite`); open pull requests with reviews and events (`OpenPRs`), one pull request and whether it can merge (`Pull`, `Mergeable`), the 30 newest merges by merge time (`RecentMerges`), a branch's head, `Behind`, `UpdateBranch`, `ApprovalPreserved`, `BotLogin`, `CommitMessages`, a comment's id (`Comment.ID`), a posted comment's address (`PostCommentAt`), a file of the default branch (`DefaultBranchFile`), reads that send the kept ETag (`getCached`), a per-call time limit (`Client.Limit`) and an atomic push of several refs with a lease on deletes (`PushRefs`). The audit's landing adds `PullCommits`, `PullFiles`, `OnBranch`, `MergePull` (a merge commit naming the head), `ClosePull` and `CommitIdentity` (the App's commit name and email).

* `[plan]` keys: `worktrees`, `base`, `key_table`, `key_class`, `data`, `data_key`, `settings_checkout`, `[[plan.copy]]` (`path`, `os`, `required`), `[[plan.submit]]` (`run`, `draft`, `skip_on_draft`; a change-file check is `run = ["landing", "change-files", "{worktree}", "{target}", "{plan}"]`, [landing daemon](landing-daemon.md)), `[plan.pr]` (`opened_by`, `draft_marker`, `check_config`). An unknown key is refused by name.
* A command is an argument list, each argument expanded: `{plan}`, `{branch}`, `{target}`, `{worktree}` and `{KEY}` for a per-place key of the worktree's `.env`. `draft` replaces `run` on a draft; `skip_on_draft` leaves the step out of one.
* The PR body: `Closes <KEY>-<n>` (from the slug `<key>-<n>-<words>`), `opened_by`, the review text (`Review: not made` without `--review-file`, `draft_marker` removed), a line for each changed path under `check_config` (a file by exact path, a folder by a trailing slash; a note for the reviewer only), and on a draft `draft_marker` last. The title is `Land <plan> (<KEY>-<n>)`.
* Invariants come from `internal/cardtext`, the parser `map-check cards --json` uses: `plan` reads the cards at the fork point (`git merge-base HEAD origin/<target>`, so a card reworded on the target since is not the branch's change) and in the tree and compares; it parses no card itself. The review file's section `Invariants, as on the cards` must quote each one as written, line breaks aside.
* Exit codes: 0 done; 1 refused (`Not made: <why>`); a failed command's own code; 3 only the PR description's edit failed (`PR description not updated: <why>`, after the push and the review request). `as-app` differs, as above.

## Runs on
Windows, Mac and Linux, with `git` on the path. The check workflow runs its tests on Linux (`-race`), Mac and Windows.

## Used by
Every project's plan sessions, through the launcher (`fomo plan ...`); the Factory's own plans.

## Touches
The project's `factory.toml`, `.env` and key table, `docs/map/` (read, at a ref), the worktree's git config (`extensions.worktreeConfig`), GitHub's REST and GraphQL API as the App, and the files the App's settings name.

## Gotchas
* The main-checkout warning compares with `[plan] base`, also when `submit --target` names another branch, and uses the `origin/<base>` the command's own fetch left: it fetches nothing more.
* `MainCheckout` takes a main checkout with a separate git directory for a bare repository and refuses it.
* The push helper is `<settings>/.fomo-bin/fomo plan credential --settings-from <settings>`; the settings checkout is `--settings-from`, else `[plan] settings_checkout`, else the main checkout. A FOMO plan runs from the Factory clone, so its main checkout is the Factory's and it passes no `--settings-from`.
* A failed `git worktree add` removes nothing a worktree already uses (another run made it): at most the branch when it points at the start and the folder when this run made it and it is empty. Never a forced removal of a worktree this run did not make.
* The credential helper's "own" repository, the one whose push may change workflows, is the origin of the folder git runs it in (the worktree: a FOMO worktree's own is efiongs-fomo), not of the settings checkout, which only holds the App. Another repository path gets contents write only; `--repo` wins.
* `submit` run from the plan's worktree (branch `wip/<plan>`) loads the `[plan]` table and key table of that worktree, so a branch that adds or changes them submits with its own, and a main checkout behind origin is never read; run elsewhere, it uses the main checkout's to find the worktree.
* GitHub refuses an App push that changes `.github/workflows/` unless the App has the Workflows permission, and an increase must be accepted on the installation before tokens get it. A repository the App is not installed on gets the reason on stderr, exit 1 and no token.
* `plan runs` needs the App's Actions: Read-only permission, accepted on the installation; without it the refusal says so. A job's log has no mark between steps: a step's lines are found by its times, which GitHub gives in whole seconds. GitHub answers a log read with a redirect to a signed address, which no message shows.
* After a checkout is moved, run `git worktree repair <each worktree path>` from the main checkout; from the moved one alone it does not.
* `new` sets `extensions.worktreeConfig` in the shared config, so the worktree's push settings stay out of the main checkout's.
* Placeholders never expand a secret: a key whose class is not `key_class` is refused, so a command reads a secret itself.
* A bare interpreter name never runs: a project writes the `{KEY}` that holds it.
* A refused review request (GitHub's 422 when it asked a code owner itself as the draft left draft) is no failure when the owner is already asked; submit goes on to auto-merge.
* A repository moved or renamed gets no token under its old name, in every program that uses `internal/githubapp`'s client (the daemon, the Monitor, `pages` among them): change the configured `owner/name` and the git remote to the new one.
* `as-app` acts for the `FOMO_IDENTITY` of its environment before the checkout's `.env`, so a shell can pass on another agent's: the `running as` line shows whose App it is.
* A draft asks no review and turns on no auto-merge, and its body ends in `draft_marker`; the final submit removes it. A failed body edit keeps the old body: when that still has the marker, auto-merge stays off.
* A final submit with new commits marks the draft ready before the push: the other way round GitHub starts two Check runs on the new commit, and a newer `check (draft)` blocks the merge for good. A push that then fails leaves the PR ready on its old commit with auto-merge off, so neither GitHub nor the [landing daemon](landing-daemon.md) merges it, approved or not; a second submit finishes it. A draft with auto-merge on is refused (GitHub itself refuses to turn it on for a draft).
* A draft skips the invariant check: it runs at the final submit.
* A project with no `docs/map` folder has no cards, on disk as at a ref: its final submit has no invariants to quote (`map-check` itself still refuses a missing map).
* The check-config note reads `origin/<target>` and the invariant check its fork point with the branch, fetched at the start: a stale local branch is not used.

## Avoid
* Writing a worktree's `.env` by hand or putting a secret in it: `plan new` writes it.
* Project names, paths or commands in the code or its tests: they come from the `[plan]` table.
* A second card parser: read cards through `internal/cardtext`.

## Removed
None known.

## Quality
* **What matters most:** a submit never pushes what a check refused, and never hides a failure.
* **Invariants:**
  * A worktree's `.env` holds only per-place keys, the secrets-file pointers, the identity name and the data key.
  * A failed `new` removes only what it made, never a worktree or branch another run made.
  * A `{KEY}` placeholder of a non-per-place key is refused.
  * `Closes <KEY>-<n>` is in every final submit's body; a slug that is not `<key>-<n>-...` is refused before anything runs.
  * A draft never asks review or turns on auto-merge.
  * A failed body edit exits 3 after the push and the review request, and never turns on auto-merge while the old body has the draft marker.
  * A final submit that does not quote each invariant its branch adds or changes is refused before the push.
  * No secret reaches a message.
* **Evidence a change needs:** `go test` of `cmd/plan` and `internal/{githubapp,planconf,planworktree,plansubmit,cardtext}` against local git and an HTTP stub; a change to the body's text is compared with the project's own earlier text.  A change to the main-checkout warning is tested on a local git fixture of the main checkout (clean, changed, untracked, ahead, other branch).
