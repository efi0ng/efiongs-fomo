---
paths:
  - cmd/map-caretaker
  - internal/mapcaretaker
  - caretaker.toml
  - caretaker-review.toml
---
# map-caretaker

## What it is
A project's map caretaker, which prunes and corrects its cards, with no model in its judgement: the prompts, the check of each pass and the submit read one set of rules, so they cannot disagree. One program, `cmd/map-caretaker`, over `internal/mapcaretaker`; its commands, settings file and a trial by hand are in `cmd/map-caretaker/README.md`.

* `next`: the first card of `map-check queue` that is not protected and not skipped.
* `prompt`, `invariant-prompt`: the first pass's prompt (map card edit) and the second pass's (invariant decisions only). The second pass is the [review](review.md) session's `commands.second_prompt`.
* `accept` (`judge.go`, `firstpass.go`, `guard.go`): the first pass's own check. Only the named card changes, plus one new card and its index line when a card is split; a protected card never changes; each changed rule line has its own `removed` or `corrected` report line naming the place that contradicts or repeats it.
* `submit` (`submit.go`): judges both passes again, applies the invariant decisions with [map-check](map-check.md), runs the settings' checks, commits as the project's App with `Card-reviewed:` (a card reviewed in full) and `Card-invariants-judged:` (a list with every line decided), pushes `<prefix><UTC date and time>` (a same-day rerun gets its own branch), opens the pull request and writes the result file. It requests no review and turns on no auto-merge: the [landing daemon](landing-daemon.md) merges it, or for a repository with no landing queue approves it for GitHub to merge. `--trial` does all but push (the pod's after command gets it for a trial run).
* `run RUN_ID CARD [DROPPED_PR]` (`internal/mapcaretaker/job`): the box's job for one card. With a dropped pull request's number (digits only, else exit 2; the job service matches each argument against any listed pattern) it reads that pull request with a read-only token. It must be the caretaker's, on the settings' branch prefix and name the card; the first pass's prompt then gets the diff of its first commit and its description, each clipped at 20,000 characters, as a starting point to keep only what still holds. One it cannot use gives a plain pass and the reason in the job's output. It makes its own clone at the target's head, reads both settings files from it, fills the session settings (refused without a `second_prompt` naming the card, or without a model) and starts one `review session`, handing on the daemon's running Factory release as `--host-package` (`--release-from`, the box's release checkout, whose `.fomo.running` note `landing.Env.DaemonPackage` reads), so its pod takes the daemon's release; it writes `job.json` for every ending. It takes `--project DIR` (the daemon's copy of the repository), which gives the target and the settings file and needs no `[landing]` table. The box side is [ci-box](ci-box.md).

The pull request and the schedule's record are the run's record.

The Factory's own settings are `caretaker.toml` and `caretaker-review.toml`; a box runs them only once its box file has an entry for the repository ([ci-box](ci-box.md)).

## Runs on
The box's job user for `run`; the leased pod for the other commands.

## Used by
The landing daemon's `map-caretaker` schedule task, which reads `job.json` and the result file and starts a rerun for a pull request closed for a conflict ([landing daemon](landing-daemon.md)).

## Touches
The project's `docs/map/`, its caretaker settings file and session settings, `map-check`, the GitHub App's key file, [review](review.md) and the model login.

## Gotchas
* When a settings check fails, the invariant edit is dropped first, then the split with its card edit, then the card's edit; a check that still fails with nothing left stops the caretaker.
* A split's new card is checked for invariants even when the named card is unchanged; a moved invariant may appear only as often as the old list held it; a split must change one index line: one added entry, or one existing line with an entry added. The invariant edit is dropped when it leaves a card over the word limit.
* A card the first pass did not finish has its edit undone, and a file the second pass changes never reaches the commit: `submit` restores the tree `invariant-prompt` judged and then applies none of that pass's decisions.
* The session settings' run command must keep OpenCode's data under `$REVIEW_PASS_DIR/data`, or the caretaker's spend is not read in full: `map-caretaker run` refuses one that does not name `REVIEW_PASS_DIR`, and settings with no `work_user`.
* A rule nested under a bold Avoid, Invariants or Quality item is protected like the list's own.
* One quote clears one rule line. An edited invariant list is refused even with a `corrected` line; only `map-check invariants apply` changes one.
* `OpenCodeFinal` returns no final message when the last step ended on `tool-calls` or `length`, or an `error` event follows. A card left out with nothing else to commit sets `Dropped`, so the daemon files its issue and skips it.
* A git failure stops the caretaker; it is never read as an empty diff. A place a report cites must be inside the clone.
* A decision missing for any numbered line leaves the whole list as it was; a decision that fails its check leaves only that line. The numbering is the one `internal/cardtext` counts, a bullet that only introduces nested ones included, and `invariant-prompt` prints it.
* A `covered` reason is checked by the principle's title only, and a lettered sub-rule whose first words the model paraphrased stays.
* Two passes on a large card can pass the model cap: the cap then cuts the second pass, the card's edit lands and its list waits for the next run.
* The guard stops on any untracked file: a clone where `.fomo/` is not ignored never passes it.
* The settings file is strict TOML, every key required except `principles_file` (and `principles_card` beside it). The box reads it from the target's head, never from the caretaker's branch.
* A card added to the Factory's `protected` list also gets an owner line in `.github/CODEOWNERS`, or an App's approval can merge a change to it.
* A subscription run records model dollars 0; its cost is the pod's charge.
* A first pass that hits the model cap lands nothing (no after command runs); the card comes round again.
* A prompt file the settings name is read from the repository root of the clone that reads it, or as the absolute path it is: the first pass's by the box's job, the second pass's by `invariant-prompt` on the pod. The box's job runs nothing of a product's: its first prompt gives the pass `word_limit_command` to run on its pod, the job's clone takes a tracked symlink as a plain file, and `review session` gets `--settings-from` the run's folder, never the clone with its `.env`.
* The caretaker may change a card's invariants without the owner seeing them (owner, 2026-12-21).

## Avoid
* A model's say in whether an invariant line changes: a decision counts only when `map-check` finds its reason.
* A settings file, prompt, cap, accept check or submit read from the branch under review, a dropped pull request's included: it could widen what the caretaker may edit or spend.
* A new card, or an edit to a protected card, beyond the one split the limits allow.

## Removed
The Python version of this tool and its job: deleted with the Python daemon; this tool replaces it. The program, package, job kind, task, settings table and card were named `map-audit`: renamed, no old name accepted. `run`'s `--target` and `--settings`, the one-box mode's: `--project` gives both.

## Quality
* **What matters most:** reliability first (a pass never changes what it may not, and its failures are visible), then maintainability, then performance.
* **Invariants:** None known.
* **Evidence a change needs:** tests that build a repository and a report and check the judge's verdict, `go test ./internal/mapcaretaker/... ./cmd/map-caretaker`, `map-check check`.
* **Only the owner checks:** the first run on a box, which spends real money.
