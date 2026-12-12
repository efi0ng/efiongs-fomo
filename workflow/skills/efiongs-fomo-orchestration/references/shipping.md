# Shipping

Read this in full on reaching Shipping, and again after a compaction at or past it: it is a
procedure, not a reference to search.

After the last step, fix any open defect in the plan's own work (loop step 3) as one bounded
executor task, then ship in this order. What could not run is written "not run (<reason>)" in
the description, never left out.

**Path.** Light unless the plan's description has a line `Shipping: full`. Every plan, small ones
included, gets the branch review (steps 1 and 2), the PR description (step 5) and the PR report
(step 6). `Shipping: full` adds only the plan's catching
tests, which the review run aims at the plan's claims. The draft PR (step 1) opens on every plan
where the project has a review run, and on a `Shipping: full` plan without one (the catching
tests post their cost on it). Agent decisions and proposed invariants do not change the path:
they go in the PR description either way (under "What's new" or "Assumed decisions").

**The branch review** is one stage and the one seam for a project's own reviewer: the project's
review run, where it has one. One reviewer on a rented machine reads the whole branch once (the plan's claims against the evidence; correctness, each finding proven by a
catching test or reported unconfirmed; push-back points), once per plan, never blocking, nothing
of it on this machine. With none, or when it could not run (step 2), the local review runs
instead, so push-back is never missing: the whole-branch quality checker in the background beside
the steward, non-blocking (told to finish in about 5 minutes, never waited on before the
steward), and the plan challenger in branch mode (a real defect is fixed before the steward, as
one bounded remediation). Save the challenger's whole return as `branch-challenger-return.md`, publish it with
`efiongs-fomo-pages` (`<plan>/branch-challenger-return.md`) and put its link on the plan issue once
(`linear link <plan> <url> --title "Branch challenger return"`; when nothing was published or `linear link` fails, `linear attach` the file); the pod review's points
are in its run record (`findings.json`). The full text of every point is kept there. The project's instructions name the review run's commands and prompt
template (its catching-tests recipe). The reviewer's brief, local or the review run's, carries the
branch's draft "What's new" (the executors' What's new lines, gathered) and asks it to name, as a
push-back point, any behaviour change that list leaves out.

1. **A draft pull request first**, through the project's submit route in its draft mode: the
   branch is pushed and a draft PR opens without asking for a review, so the review's cost is
   recorded on it and one paid run per head is guarded. The project decides how its draft treats
   card coupling. With no draft (see Path), step 2 starts the local review.
2. **Start the review in the background** (`hc run --bg`, so the owner can watch it in a child
   terminal) with a prompt from the project's template: the plan, each step with its evidence
   plan, the progress log's path. Go on with steps 3 and 4 meanwhile. If the review cannot be
   reached (the rented-machine service or its box is down), stop and say you cannot continue;
   never start that box yourself. If no machine is granted within 20 minutes, none fits the
   price cap or the run fails, the PR says "review: not run (<reason>)" and the local review runs (the challenger now). Wait at most 60 minutes for a running review. A
   paid run is never repeated for the same head without the owner's word.
   **When the result is in:** a confirmed bug in the plan's own work (a catching test failed and
   was judged a code bug, or a real defect the challenger found) goes back as one bounded
   remediation (`references/remediation.md`). Sort the findings by the project's edge-case rules,
   in the reviewer's order (most serious and likely first): rule 1, a kept test; rule 2, fixed by
   design or without a new test, the red-then-green recorded, the catch test not brought in; rule
   3, accepted, one line on the card. Read each unconfirmed finding and decide. An evidence gap
   (the checker's) is a row of the description's Quality "Not shown" table (the claim, and what was done about it in a few words), push-back points (the
   challenger's or the review run's) go into "Where to push back" as the point's summary line, copied as written,
   with the session's reply beside it, and become follow-ups when worth it. Each `Without evidence:` line of
   the challenger's return is listed there too, after the open points, one line as written, marked Not checked, with a one-sentence reply only when you checked it. Record the counts, fixes and run cost in the
   progress log. Prose-only commits after the reviewed head (the steward's, the default branch's
   merge) do not run it again. A remediation or small fix committed after the steward has run gets
   one more short steward pass over its Map handoff (the lookup over that fix's paths), before the
   final merge and the map re-check.
3. **Close the bookkeeping on the plan's branch, before landing.** There are no digests: the
   progress log lives on the branch and is deleted at closing. Where the project has a system map, run the
   `efiongs-fomo-map-steward` subagent (its definition says what it folds and checks) with the
   plan text, slug, progress log path, the map facts from `AGENTS.md` (where the map is, any
   checks of the project's own), every **Map handoff** (steps, remediations, small fixes) and the
   executor reports' `Proposed invariants:` lines and, when in, the review's outcomes. The
   steward alone updates the cards. A card never points at an undecided issue (`efiongs-fomo-map/references/card-format.md`,
   "What a card may say"). Put the log's closing entry in your own summary and the plan's
   comment, the shipping record, not a file.
   Shipping record (a comment on the plan). Reader uses (the owner; a later session that needs
   what the deleted log held): each step's commit and what it changed; the review's outcome and
   the fixes; what the steward folded; what was not run; the follow-ups.
   Shape: one list for each of Steps (key, title, link, commit, one line), Review, Map, Not run,
   Follow-ups; an empty one says "None". Example: `references/examples/linear-comments.md`.
   With no map, write the closing entry in the log, keep what is durable in the plan's
   Linear issue and delete the log in the closing commit (git history keeps it). Nothing is
   written in the worktree after the merge.
4. **Merge the default branch into the plan branch** (merge, never rebase a pushed branch), then
   run the map check again (shared, then the project's own); if the merge brought in progress
   logs or digests of other plans (older plans still write them), have the steward fold them too,
   or say it did not.
5. **The PR description** (every plan): one Markdown text, written once, in the project's
   disposable area outside the worktree. Wait for the review here if still running (at most the
   60 minutes), and for the local checker at most 10 minutes past the merge; what is not back is
   "not run (still running at <time>)". The text is the permanent record, the text submit puts
   in the PR description, and the source of the PR report. Its first line is `Closes <plan
   issue>`, written once: by you, or by the project's submit tool where that adds it. It is the one issue key written bare.
   PR description. Reader uses (the owner; later, an agent that finds the change in the PR):
   - a decision beyond approving, and anything still red, when there is any;
   - what is new, each item tagged `(invariant)`, `(code)` or both;
   - each assumed decision with its effect;
   - the owner's checks and any preview; the screenshots, by name;
   - the push-back points and their state;
   - the review's counts, the claims not shown, the net tests.

   Shape, in order. After `Closes`, the built-at line (`Built at <head>`, and what came after the
   review), as a plain line. Then, only when true, one plain line each: `You decide: <the decision>`
   (a decision beyond approving: a spend, a choice between options, a product change) and
   `Still red: <what>` (a red check or a confirmed bug not fixed). With neither there is no such
   line; never "Approve, or say what to change". Then, each heading with its count:
   - What's new: not a description of the change. The first item is the change that was asked
     for, in one line: what the owner now has. Each further item is one behaviour that could
     catch the owner out or changes a fundamental part of how the system works: what happens,
     and what the owner must do or know, in at most two sentences. Test for each item: would the
     owner act or decide differently knowing it? If not, it is not listed (the code and the diff
     hold it). Weigh every decision, checked or assumed, and every invariant (the executors'
     What's new lines and Proposed invariants); list the ones that pass the test, by their
     effect. An `(invariant)` item says what the owner can now rely on, what is now refused or
     stopped, or what the owner must do differently, and for a changed one what it was before, in a
     few words; it never restates the rule or the mechanism. An item never holds how it is built (files, functions, sizes, commands), a list of
     places or variants, any history but that "before", a step's issue key or a reason. No card names. "None" is
     valid and is written. What belongs to another section stays there once: what the owner must
     do goes in "Cost and your checks" only.
   - Assumed decisions: each with its effect.
   - Cost and your checks: the owner's checks and the preview; the screenshots, by name, when
     there are any. No spend line: the Landed comment gives the total. Only what the owner still has to do: a check, approval or setup job already done is not listed or recounted. With nothing left, `Your checks: None further.` (and `Your setup: None further.` where that line exists); with nothing ever needed, `None`.
   - Where to push back: every point, fixed or not, none left out, as its number and the point's summary
     line, copied as written (the session writes one only when a return has none, and says so in
     the section's line), then the session's reply. The full text stays in the review's run record
     (`findings.json`) or the plan issue's "Branch challenger return"; the report does not say so. The
     reply starts with its state and is one or two sentences: what was done or why not, and the commit, with no
     retelling of the point; the fixed points in a `<details>` with their count. After the open points, outside the
     fold, each `Without evidence:` line, one line as written, marked Not checked (a one-sentence reply only when
     checked); the section's line counts them ("7 points · 2 without evidence").
   - Quality, what the owner acts on and no more:
     - one line with the review's counts and the head it ran at, or "Review: not run (<reason>)";
     - "Not shown (n)", then a Markdown table of two columns, `Claim` and `What was done`: one row
       for each claim no run shows, the step named at the start of the claim where there is one,
       each cell short with no reasoning; "Not shown: None" (no table) when none;
     - one line only when true: the fixes were not reviewed again, and why;
     - the net tests, with the reason only when over budget (never a gate).
     No list of what was run, no account of how the review ran or what the checker did, no cost.

   A section holds its heading, its count and its content: no sentence that would read the same in
   every report (what a section is, how to read it, where something always lives). A line stays only
   when it is true this time and changes what the owner does ("Review: not run (<reason>)", "reused
   from <sha>", "the summaries are the session's: the return had none"). The `Built at` line varies
   and stays.

   Before submit, check the finished text against the writing rules, sentence by sentence (rule
   2: sentence lengths; rule 8: no paragraph over three sentences).
   It has no "Decisions made for you", "Proposed invariants" or "Trade-offs and deviations"
   section: a step's deviations and its decisions with no notable effect are the comment on that
   step. Screenshots are named, never embedded. A pull request carries no link to a report. Example: `references/examples/pr-report-data.md` (the description, then the footer
   of step 6).
6. **Submit, then the PR report.** Submit with the file: it marks the draft PR ready (or opens
   the PR) and asks for the review, with the file's text as the PR description; the plan moves to
   In Review. No Backlog issue per proposal. Then write the report's data file: a copy of the
   description's text unchanged, a line `---`, and the footer (`ISSUE`, `PLAN_TITLE`, `DATE`,
   `SLUG`, `HEAD_COMMIT`, `OUTPUT`, `SCREENSHOTS`: one `path | caption` for each screenshot the
   executors saved, or `none`). Run the `efiongs-fomo-report-writer` subagent with
   `references/pr-report.html`, that file and the example; it returns the path (it
   needs `pi-subagents` on PI). Do not build the HTML yourself. Publish the file with
   `efiongs-fomo-pages` as `<plan>/pr-report.html`, put its link on the plan issue once
   (`linear link <plan> <url> --title "PR report"`) and give it to the owner; the page is the
   record. When nothing was published or `linear link` fails, attach the file (`linear attach <plan> <file> --title "PR report"`). Check it names the current head. Comment on the plan, in the form of "Submitted"
   below.

**A re-submit** (after review comments or a red landing) rewrites the description and remakes
the report for the new head, and posts one comment on the PR.
Re-submit comment. Reader uses (the owner; the PR watch's reader): the new head; each change
since the last head. Shape: a first line with the new head, then one line for each change, in the
order of the commits: the commit, what it changes by its effect. Example:
`references/examples/linear-comments.md`.
The review goes through the re-run judge after a round of fixes, before the re-submit. A diff since
the reviewed commit touching only prose (progress log, cards, report, docs) reuses the earlier
review, with no model. Otherwise one fresh read-only judge on a small, fast model gets the diff
from the reviewed commit to the new head (bookkeeping left out), the earlier review's points and
the plan's one-paragraph summary, and answers `rerun` or `reuse` with a one-line reason: rerun
when the fixes add behaviour, files or paths, or change code beyond what the earlier points
asked; reuse when the diff only answers earlier points, adds tests, or is small and local, and
when in doubt (the landing's suite is the gate). It takes about a minute and only reads. A
`rerun` of a paid review run still needs the owner's agreement. "Where to push back" says "reused
from <sha> (judge: <reason>)" or "rerun at <sha>". It covers the local challenger and a project's
own reviewer alike.

Follow the default branch's text, whatever the plan's branch was made from.

After the review is asked:

1. **The owner's checks** (conventions, "The owner's checks": shape and example there): one
   comment on the plan, on a preview of the branch where the project has one, before approval. With no preview, assign the plan to the owner and leave
   it In Review once landed, for them to close.
2. **Approval.** The owner's approval of the PR's current head commit is the go-ahead; a push
   after it needs a new one. Land only by the project's route (a daemon, or a landing script),
   never by hand.
3. **Watch the landing** with the PR watch the project's `AGENTS.md` names, in the background or in bounded foreground rounds. If it stops on a failure the owner may accept (a known flaky test that
   passes alone), ask them to accept and land rather than rerunning the whole check: with a
   landing script, record who authorised it, quoted, in the progress log and finish through its
   accept option; with pull requests the owner applies the accept label. If it fails on
   something the branch caused, fix it on the branch and submit again. If submit refuses on
   static-check findings, fix them in one short bounded executor task and submit again: fix the
   code, never silence a finding; baselines and suppressions stay the owner's. If the landing's
   comment says the cause is unclassified, the fixing commit also adds the label line to the
   project's causes file (as `AGENTS.md` names it), with a `#` reason line above it, even when
   another session opened the PR: whoever fixes a red landing has just found its cause.
4. **Landed.** Comment on the plan; the landing sets it Done (or leaves it In Review for the
   owner's checks). The PR's total cost is one line of the landing's own comment, built by code.
   Landed comment. Reader uses (the owner; the PM): the landing commit and release; whether
   checks remain for the owner; whether the worktree and branch are removed. Shape: one or two
   lines, in that order. Example: `references/examples/linear-comments.md`.
5. **Release and deploy** only as `AGENTS.md` describes (some projects release from change files
   through their landing daemon, and a session writes no release). A release's notes go in
   `CHANGELOG.md`, its checks as a comment on the issue of each plan it ships.
6. **Remove the worktree and branch** once landed (and deployed, if it is), as `AGENTS.md`
   describes; if they must stay, say why in a default comment on the plan
(`efiongs-fomo-prose/references/issue-writing.md`).

A plan the owner drops is set Canceled with a canceled comment (same guide); ask before removing a branch
that has unlanded commits.
