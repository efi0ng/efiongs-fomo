# map-audit changelog

## 0.2.1

The built-in model price list it includes (read 2026-12-23) adds claude-opus-5-6, claude-sonnet-5-6 and gpt-6.3-astra and the OpenAI cache-write and long-prompt rates.

## 0.2.0

The default folders are the Factory's own, under one machine folder (`efiongs-fomo` in the local app data folder on Windows, in the user config folder elsewhere); an older folder is used while it exists and the new one does not. Downloaded programs start afresh in the Factory's cache folder. `AFT_CACHE` and every path setting still win.

## 0.1.4

The quality package this tool imports gained the timing-log commands. What this tool does has not changed.

## 0.1.3

Starts its programs through the Factory's command starter, so a program started by one with no console window opens none. Nothing else changes.

## 0.1.2

Rebuilt with the landing daemon package, which now carries a project's notes (printed by `landing daemon check`, said by the daemon at start); nothing changes in `map-audit`'s own behaviour.

## 0.1.1

The suite's shared dependency list changed (the Monitor's window libraries were added), and the job runner it shares gained a hidden start for the Monitor, which gives this tool a new version number. What this tool does has not changed.

## 0.1.0

New tool `map-audit`: a project's map audit, with no model in its judgement.

* `accept --settings FILE --card CARD --report FILE|-` is what the first pass runs before it finishes: the guard (only the named card changes in place, a split adds one linked new card, a protected card never changes) and the acceptance check of the card's edit against the report lines. A rule line that changed or went needs its own `corrected` or `removed` line, quoting enough of it to match no other line of the card; an invariant list that was edited is refused, even with a `corrected` line (a split may move a line whole).
* `next` prints the first card of `map-check queue` that is neither protected nor skipped.
* `prompt` prints the first pass's prompt; `invariant-prompt` (the review session's `second_prompt`) judges the first pass, undoes an edit that fails, and prints the invariant pass's prompt, or nothing when the list needs no judging.
* `run RUN_ID CARD` is the audit's job on the box, started by the job service: it reads the App's and the model's keys from the box's secrets file by path and refuses at no cost when one is missing, a cap is not a dollar amount within the session settings' own, a protected card is asked for or the protected list is empty; it fetches the target's head, fills the session settings, starts `review session` once, and leaves `job.json` for the schedule (the session's result, its cost, or why there is none). No key is on a command line or in anything it says or leaves.
* `submit` (the session's `after`) judges the first pass again, uses nothing a second pass changed, applies the invariant decisions with `map-check invariants apply`, runs the project's checks (dropping the invariant edit, then the split, then the card when one fails), commits as the GitHub App whose key file it is given, pushes `<branch_prefix><UTC date>`, opens the pull request without a review or auto-merge, and writes one result file. `--trial` does all but push and open.

`run` refuses session settings whose `run` command does not keep OpenCode's data under `$REVIEW_PASS_DIR/data`, since the audit's spend could not then be read in full, and settings with no `work_user`, which would run the model as the pod login.

The project's facts (protected cards, branch prefix, card folder, principles card, prompts, checks, word-limit command) are in the settings file; see the tool's README for its fields, the word-limit command's output and a trial by hand.
