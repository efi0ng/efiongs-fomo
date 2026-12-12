---
name: efiongs-fomo-quick-fix
description: "Use when the owner asks for a quick fix, fast fix or fast lane on a small Linear issue whose cause and cure are already known, without refinement. Triggers: \"quick fix\", \"fast fix\", \"fast lane\". Rules shared with efiongs-fomo-linear/references/conventions.md, read first."
---

# efiongs-fomo: quick fix

A small, already-diagnosed fix goes from issue to pull request without refinement; the session
stops at submit. Rules live in the project's `AGENTS.md` or
`efiongs-fomo-linear/references/conventions.md`; this skill gives conditions and order.

## When it applies

Only on the owner's word, asked directly or relayed by the PM; quote it and its source in the
start comment. Without it, stop and ask. All must hold, checked against issue and code:

* the fix is clear and low-risk;
* it has the project's label (`AGENTS.md`), no sub-issues, not `refining`, and no other session
  has it In Progress or In Review;
* no owner decision open (money, significant product change, compatibility);
* no new mechanism, no UI change needing judgement by screenshot;
* no paid trial beyond the landing; no owner check.

If one fails, say which; full refinement.

## Scope

The fix, plus what the conventions' "Small faults" rule adds: what the change leaves behind and
the small faults met on the way, in the same pull request. A file the issue does not name is no
reason to stop. Stop only for an owner decision, a new mechanism or a job much bigger than the
issue says: pushed commits stay; comment why; the issue goes back to Todo, unlabelled; keep the
worktree.

## Exception to the conventions

Worked without being Refined; no steps, no progress log. The pull request description is the
PR description in its ordinary shape (`efiongs-fomo-orchestration/references/shipping.md`, "The
PR description"), nothing added: no record, deviations, commits, commands or conditions. Its
Quality part carries the proof and "Review: not run (quick fix)". It is passed at submit as
`AGENTS.md` says to put text into it. Commits end `Part of` the issue, never a closing word.
Example: `references/examples/quick-fix-description.md`.

The proof is whatever suits the change: a behaviour change gets a test on inputs it builds; a
removal or a wording change needs none beyond the checks the project runs at submit.

The record is that description plus the start comment. A deviation from the issue's stated fix
that changes what the owner gets or must do is one default comment on the issue (`efiongs-fomo-prose/references/issue-writing.md`), when it happens; one
that changes nothing that matters is written nowhere.

## Order

1. Status In Progress, and the start comment, with the client and login `AGENTS.md` names.
   Start comment. Reader uses (the owner; a later session): the owner's words and their source;
   the fix. Shape: `Quick fix on the owner's word:` the quote and source; `Fix:` what changes,
   by file or area. Example: `references/examples/quick-fix-start-comment.md`.
2. Set the slug the branch scheme needs; rename the tab only where `AGENTS.md` says how.
3. Make the plan worktree as `AGENTS.md` says; never use the main checkout.
4. Fix, with its proof; add the change files and the cards the checks name. The fix commit
   carries no `Card-checked:` line. For each affected card that needs no edit, a commit of its own
   after the fix, changing only cards (`docs/map/`), carries
   `Card-checked: docs/map/<card>.md`; with no card edited it is `git commit --allow-empty`.
5. Commit with the plan trailer; push after the first.
6. Merge the target into the branch; submit by the project's route with the description; In Review.
7. No pod review (the paid run Shipping starts); the checks and the owner's approval still gate.
8. Stop at submit, on any machine: no PR watch. Report through the channel the prompt names,
   else the start comment and the pull request are the report. Leave the worktree and branch.

## After submit

A session told how the pull request ended (by the owner, the PM, or the project's landing):

* **Landed:** comment on the issue in the form of the Landed comment
  (`efiongs-fomo-orchestration/references/shipping.md`; on a red landing, also the escaped
  issue the landing filed); update the main checkout and remove the worktree and branch as
  `AGENTS.md` says.
* **Not landed:** follow `AGENTS.md` for a landing that does not land: fix a failure the branch
  caused and submit again. A stop (no machine fit) or a result asking for re-approval is not the
  branch's failure: label `needs owner`, ask for re-approval, push nothing. The issue stays In
  Review.

Each wait on the owner: `needs owner`, a comment in its shape (conventions, "Labels"), the owner assigned, a report. Any other comment above, except the start and landed ones, is a default comment (`efiongs-fomo-prose/references/issue-writing.md`).

## A project with no pull request

Where `AGENTS.md` says commits go straight to the target, push as it says, run no PR watch,
the closing comment gives the commit and the proof in one or two lines; set the issue Done (In Review if the owner has checks).
