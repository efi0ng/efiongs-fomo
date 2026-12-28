# plan changelog

## 0.5.0

New: `plan runs [--branch BRANCH | --commit COMMIT] [--repo OWNER/NAME] [--lines N]` shows a branch's or a commit's GitHub Actions runs, each with its status or conclusion, and for a failed one the failed step and the end of its log. It works without `gh` and only reads, with a token of `actions: read` and `metadata: read`. The App needs the Actions: Read-only permission, accepted on its installation.

## 0.4.1

A relative `SETTINGS_FILE` or `SECRETS_FILES` path written in a checkout's `.env` is now read from that checkout's folder, not from the folder the command runs in. Absolute paths and paths set in the environment are as before.

## 0.4.0

`new` turns the Factory's git hooks on in the main checkout when its `factory.toml` has a `[hooks]` table, and makes nothing when that is refused.

## 0.3.0

`plan new` and `plan submit` print a warning, last, when the project's main checkout has changed or untracked files, commits not on `origin/<base>`, or another branch checked out. It names the files and says what to do; it never changes the exit code or stops the command.

## 0.2.2

No change in what it does: it imports packages that gained the Factory host file's place and reader (`machinedir.HostFiles`, `agentconf.ReadHost`).

## 0.2.1

The shared identity check moved into the secrets package; no change in behaviour.

## 0.2.0

Settings and secrets are read from the Factory's own folder first: the base's `secrets` folder holds `settings.env`, `secrets.env` and `secrets.<FOMO_IDENTITY>.env` (the identity is a name, never a path; `plan new` copies it into a worktree's `.env`). The checkout's `.env`, the files `SETTINGS_FILE` and `SECRETS_FILES` name, and the environment follow, each beating the one before; an empty value is unset and replaces nothing. A set `SETTINGS_FILE` no longer replaces the Factory's file, and `--secrets-file` replaces only the project's `SECRETS_FILES`.

A project with no key table still gets its pointers and `FOMO_IDENTITY` in the new worktree's `.env`.

## 0.1.11

Starts its programs through the Factory's command starter, so a program started by one with no console window opens none. Nothing else changes.

## 0.1.10

The suite's shared dependency list changed (the Monitor's window libraries were added), which gives every tool a new version number. What this tool does has not changed.

## 0.1.9

No change of behaviour: the shared card reader now also reports the lines each invariant sits on, for `map-check`.

## 0.1.8

A comment read from GitHub carries its id, and a file can be read on a repository's default branch. Nothing a plan command does changes.

## 0.1.7

The GitHub client's calls gained a per-call time limit, conditional reads and the daemon's pull request, status, comment and atomic-push calls; no change to what this tool does. Its pull request comment reads now send the kept ETag.

## 0.1.6

Built with the GitHub App package, which gained a read-only call for a commit's statuses (the landing tool's); nothing changes in this tool.

## 0.1.5

Rebuilt only: the module's `go.mod` and `go.sum` gained `modernc.org/sqlite` for `model-use`, and both are part of every tool's source hash. Nothing changes in this tool.

## 0.1.4

The shared GitHub App client's comment listing also gives each comment's time (used by `review ask`); `plan` itself behaves as before.

The shared GitHub App client gains comment listing and posting (used by `review run --pr`); `plan` itself behaves as before.

No change in what it does: it is rebuilt because the shared secrets-file package gained a lookup used by `review`.

## 0.1.3

`plan submit` no longer fails after marking a draft ready in a repository with code owners: GitHub asks the owner itself and refuses the second request (422), and submit now goes on to turn on auto-merge when the owner is already asked.

## 0.1.2

`plan submit` run from the plan's worktree uses that worktree's own `[plan]` table and key table, not the main checkout's: a branch that adds or changes `[plan]` is submitted with its own, and a stale main checkout is never read.

## 0.1.1

`plan --version` prints `plan v<version> (efiongs-fomo <tag>)`, as every tool does. The first release with `plan` failed to publish without it.

## 0.1.0

New tool: plan submit, with plan new and plan credential. `plan submit <plan> [--target B] [--review-file F] [--draft] [--settings-from CHECKOUT]` refuses a dirty tree or a tree not on wip/<plan>, runs the [[plan.submit]] commands of the project's factory.toml, pushes as the GitHub App and opens or updates the PR with `Closes <KEY>-<n>`, the review text and the [plan.pr] lines; a final submit asks the owner's review and turns on auto-merge, and refuses a card invariant the branch adds or changes that the review file's section "Invariants, as on the cards" does not quote. Exit 3: only the PR description's edit failed. `plan new` starts from origin's base, fetched first, and refuses before making anything when origin cannot be asked or `<settings>/.fomo-bin/fomo` is missing (run `fomo-agents install`); the invariant check compares with the branch's fork point from the target; a failed `git worktree add` removes nothing another run made.
