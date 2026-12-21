MINOR

New tool `map-audit`: a project's map audit, with no model in its judgement.

* `accept --settings FILE --card CARD --report FILE|-` is what the first pass runs before it finishes: the guard (only the named card changes in place, a split adds one linked new card, a protected card never changes) and the acceptance check of the card's edit against the report lines. A rule line that changed or went needs its own `corrected` or `removed` line, quoting enough of it to match no other line of the card; an invariant list that was edited is refused, even with a `corrected` line (a split may move a line whole).
* `next` prints the first card of `map-check queue` that is neither protected nor skipped.
* `prompt` prints the first pass's prompt; `invariant-prompt` (the review session's `second_prompt`) judges the first pass, undoes an edit that fails, and prints the invariant pass's prompt, or nothing when the list needs no judging.
* `submit` (the session's `after`) judges the first pass again, uses nothing a second pass changed, applies the invariant decisions with `map-check invariants apply`, runs the project's checks (dropping the invariant edit, then the split, then the card when one fails), commits as the GitHub App whose key file it is given, pushes `<branch_prefix><UTC date>`, opens the pull request without a review or auto-merge, and writes one result file. `--trial` does all but push and open.

The project's facts (protected cards, branch prefix, card folder, principles card, prompts, checks, word-limit command) are in the settings file; see the tool's README for its fields, the word-limit command's output and a trial by hand.
