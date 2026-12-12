# Writing an issue or a comment

Every text here follows the ten rules in [report-writing.md](report-writing.md) and has every `Reader uses` item of its definition. This file says what each text holds. It restates no rule.

## A Backlog issue

Reader uses (the owner, who decides whether to take it; then the refinement session):

* what is wanted (the title);
* why it is wanted, in the owner's words, with the read facts behind it;
* what is proposed;
* each open point, and whose it is;
* how to tell it is done;
* what is left out.

Shape: these `##` headings, in this order. The title says what is wanted; no heading repeats it. (An example shows it on a `Title:` line, which is not part of the description.) Most issues are small: the two required headings and nothing else, as `examples/small-issue.md`. The others are for an issue with a design or open points.

| Heading | When | Holds |
| --- | --- | --- |
| `## Why` | always | a list; the owner's words, where there are any, quoted and dated; a read fact behind the reason, at a named commit |
| `## Proposed` | when there is a proposal | numbered items |
| `## Open` | when a point is open | each point marked: for the owner, for refinement, or not known |
| `## Done when` | always | lines that can be tested |
| `## Not in this issue` | when something close is left out | a list |
| `+++ Agent notes` | when there is agent detail | read facts, paths, commands, reproductions |

Cut before you send:

* `Why` is one line when one reason is known.
* A fact, a question or a place is in one section, once. `Open` and the agent notes repeat nothing from another section.
* Write `Done when` first. `Proposed` holds only what no `Done when` line says, such as a design choice; when that is nothing, leave `Proposed` out.
* A read fact that is not a reason goes in the agent notes, or is left out.
* Leave out an optional section that holds nothing the reader acts on. Never fill one to have it.
* Write no open point or exclusion that your facts do not hold.
* Stop when the next cut would lose a fact the reader acts on.

Examples: `examples/small-issue.md`; with every heading, `examples/backlog-issue.md`.

A plan description, a step description and a quick-fix issue keep the shapes of `efiongs-fomo-refinement` and `efiongs-fomo-quick-fix`, not this one.

## A sub-issue that is not a plan step

Reader uses (the session that works it): what it does; how to tell it is done. Its parent holds the Why.

Shape: one line saying what it does, then `Done when:` and a list. Example: `examples/sub-issue.md`.

## A comment

A kind with a shape uses it. The shape and its example are in the file named here.

| Kind | Defined in |
| --- | --- |
| Owner's checks; `needs owner` | `efiongs-fomo-linear/references/conventions.md` |
| Orchestration started; step done | `efiongs-fomo-orchestration/SKILL.md` |
| Shipping record; submitted; re-submit; landed | `efiongs-fomo-orchestration/references/shipping.md` |
| Ready to orchestrate | `efiongs-fomo-refinement/SKILL.md` |
| Quick-fix start | `efiongs-fomo-quick-fix/SKILL.md` |
| Owner decision; correction; canceled | below |

Any other comment is a default comment. Reader uses (the owner, or the session that picks the issue up): what they must do or know; each fact behind it. Shape: a first line that says it, then a list, one fact on each line. Example: `examples/comments.md`.

A comment holds only what its reader acts on. Leave out:

* what the issue, a commit or an earlier comment holds: name the commit or link the comment. Never link the progress log, which is deleted at closing;
* how you found a fact, and what went as expected;
* the key, title or link of the issue the comment is on.

A step in progress gets a comment only for `needs owner`, an owner decision, or a remediation pass starting. Other progress waits for the step-done comment.

### Owner decision

A session records a decision the owner gives it while a plan runs, and the PM records the ones it relays. During refinement the plan's `Decisions` hold it: no comment. Reader uses (the session; later, the owner): the decision, by whom and when; what it applies to; what follows.

Shape: `Owner decision, <date>:` (or `Owner decision, <date>, via the PM:`) and the decision in one sentence; `Applies to:` the issue (key, title, link); `Then:` what follows. Example: `examples/comments.md`.

### Correction

Reader uses (anyone who read the comment): which comment was wrong; what is right.

Shape: `Correction to` the earlier comment (its date and time, or its link); `Wrong:` the line; `Right:` its replacement. Example: `examples/comments.md`.

### Canceled

Reader uses (the owner; a later session): that the issue is dropped, by whom, and why; what is left behind.

Shape: `Canceled, <date>, by` who; `Why:` one sentence; `Left:` the branch or worktree that stays, or `Nothing`. Example: `examples/comments.md`.

## Sending the text

`linear` is the client, `KEY` the team key and `LABEL` the project label, as in `efiongs-fomo-linear/references/conventions.md`. Write the text to a file in the project's disposable folder, then send the file; a text with line breaks is never one shell argument.

* One issue: `linear create --team KEY --label LABEL --status Backlog --description-file PATH "<title>"`.
* A sub-issue: add `--parent ISSUE`. It gets the parent's project and milestone.
* An issue in a project: add `--project NAME`, and `--milestone NAME` for the obvious milestone (`linear milestones --project NAME`). Create a project (`project-create`), or create or rename a milestone, only as conventions, "Projects and milestones", says.
* A relation: `linear relate ISSUE OTHER [--type related|blocks|duplicate]`.
* Change a text: `linear edit ISSUE --description-file PATH`, never cancel and recreate.
* A comment: `linear comment ISSUE --body-file PATH`.
