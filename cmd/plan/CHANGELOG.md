# plan changelog

## 0.1.1

`plan --version` prints `plan v<version> (efiongs-fomo <tag>)`, as every tool does. The first release with `plan` failed to publish without it.

## 0.1.0

New tool: plan submit, with plan new and plan credential. `plan submit <plan> [--target B] [--review-file F] [--draft] [--settings-from CHECKOUT]` refuses a dirty tree or a tree not on wip/<plan>, runs the [[plan.submit]] commands of the project's factory.toml, pushes as the GitHub App and opens or updates the PR with `Closes <KEY>-<n>`, the review text and the [plan.pr] lines; a final submit asks the owner's review and turns on auto-merge, and refuses a card invariant the branch adds or changes that the review file's section "Invariants, as on the cards" does not quote. Exit 3: only the PR description's edit failed. `plan new` starts from origin's base, fetched first, and refuses before making anything when origin cannot be asked or `<settings>/.fomo-bin/fomo` is missing (run `fomo-agents install`); the invariant check compares with the branch's fork point from the target; a failed `git worktree add` removes nothing another run made.
