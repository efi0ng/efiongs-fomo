---
paths:
  - cmd/map-audit
  - internal/mapaudit
---
# map-audit

## What it is
A project's map audit with no model in its judgement: the prompts, the check of each pass and the submit read one set of rules, so they cannot disagree. One program, `cmd/map-audit`, over `internal/mapaudit`; its commands, settings file and a trial by hand are in `cmd/map-audit/README.md`.

* `next`: the first card of `map-check queue` that is not protected and not skipped.
* `prompt`, `invariant-prompt`: the first pass's prompt (map card edit) and the second pass's (invariant decisions only). The second pass is the [review](review.md) session's `commands.second_prompt`.
* `accept` (`judge.go`, `firstpass.go`, `guard.go`): the first pass's own check. Only the audited card changes, plus one new card and its index line when a card is split; a protected card never changes; each changed rule line has its own `removed` or `corrected` report line naming the place that contradicts or repeats it.
* `submit` (`submit.go`): judges both passes again, applies the invariant decisions with [map-check](map-check.md), runs the settings' checks, commits as the project's App with `Card-reviewed:` (a card reviewed in full) and `Card-invariants-judged:` (a list with every line decided), pushes `<prefix><UTC date>`, opens the pull request and writes the result file. It requests no review and turns on no auto-merge: the [landing daemon](landing-daemon.md) lands it. `--trial` does all but push (the pod's after command gets it for a trial run).
* `run` (`internal/mapaudit/job`): the box's job for one card. It makes its own clone at the target's head, reads both settings files from it, fills the session settings (refused without a `second_prompt` naming the card, or without a model) and starts one `review session`; it writes `job.json` for every ending. The box side is [ci-box](ci-box.md).

## Runs on
The box's job user for `run`; the leased pod for the other commands.

## Used by
The landing daemon's `map-audit` schedule task, which reads `job.json` and the result file ([landing daemon](landing-daemon.md)).

## Touches
The project's `docs/map/`, its audit settings file and session settings, `map-check`, the GitHub App's key file, [review](review.md) and the model login.

## Gotchas
* When a settings check fails, the invariant edit is dropped first, then the split with its card edit, then the card's edit; a check that still fails with nothing left stops the audit.
* A split's new card is checked for invariants even when the audited card is unchanged; a moved invariant may appear only as often as the old list held it; a split must change one index line: one added entry, or one existing line with an entry added. The invariant edit is dropped when it leaves a card over the word limit.
* A card the first pass did not finish has its edit undone, and a file the second pass changes never reaches the commit: `submit` restores the tree `invariant-prompt` judged and then applies none of that pass's decisions.
* The session settings' run command must keep OpenCode's data under `$REVIEW_PASS_DIR/data`, or the audit's spend is not read in full: `map-audit run` refuses one that does not name `REVIEW_PASS_DIR`, and settings with no `work_user`.
* A rule nested under a bold Avoid, Invariants or Quality item is protected like the list's own.
* One quote clears one rule line. An edited invariant list is refused even with a `corrected` line; only `map-check invariants apply` changes one.
* `OpenCodeFinal` returns no final message when the last step ended on `tool-calls` or `length`, or an `error` event follows. A card left out with nothing else to commit sets `Dropped`, so the daemon files its issue and skips it.
* A git failure stops the audit; it is never read as an empty diff. A place a report cites must be inside the clone.
* A decision missing for any numbered line leaves the whole list as it was; a decision that fails its check leaves only that line. The numbering is the one `internal/cardtext` counts, a bullet that only introduces nested ones included, and `invariant-prompt` prints it.
* A `covered` reason is checked by the principle's title only, and a lettered sub-rule whose first words the model paraphrased stays.
* Two passes on a large card can pass the model cap: the cap then cuts the second pass, the card's edit lands and its list waits for the next run.
* The guard stops on any untracked file: a clone where `.fomo/` is not ignored never passes it.
* The settings file is strict TOML with every key required, and the box reads it from the target's head, never from the audit's branch.
* A subscription run records model dollars 0; its cost is the pod's charge.

## Avoid
* A model's say in whether an invariant line changes: a decision counts only when `map-check` finds its reason.
* A settings file, prompt or cap read from the branch under audit: it could widen what the audit may edit or spend.
* A new card, or an edit to a protected card, beyond the one split the limits allow.

## Removed
The Python map audit and its job: deleted with the Python daemon; this tool replaces it.

## Quality
* **What matters most:** reliability first (an audit never changes what it may not, and its failures are visible), then maintainability, then performance.
* **Invariants:** None known.
* **Evidence a change needs:** tests that build a repository and a report and check the judge's verdict, `go test ./internal/mapaudit/... ./cmd/map-audit`, `map-check check`.
* **Only the owner checks:** the first run on a project's box, which spends real money.
