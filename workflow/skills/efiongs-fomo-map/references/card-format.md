# Card format

A card is `docs/map/<name>.md`: short, one subject, kebab-case name. It starts with front matter,
then these sections in this order, with these exact headings, then any optional sections the
project has switched on (below). No section is empty: where there is nothing to say it says
"None known".

```
---
paths:
  - src/payments
  - docs/payments.md
---
# <Subject>

## What it is
## Runs on
## Used by
## Touches
## Gotchas
## Avoid           (optional: only when the project switches it on)
## Removed
## Quality        (optional: only when the project switches it on)
```

Standing decisions is retired: nothing is written in it. `map-check` 1.4.0 or later (suite v0.20261202.1) accepts a card without it, and still accepts it right before Gotchas on older cards; an older `map-check` requires it.

A card is short and holds only what the code cannot tell an agent. How to write it is under
"Writing card text" below; read that, and its example, before writing any card text.

* `paths`: repo-relative files or folders that hold the code or config the card describes. Each
  must exist. The submit rule watches them: a branch that changes a file under them changes the
  card. A branch that leaves a card unedited names it in a commit message instead, with a line
  `Card-checked: docs/map/<card>.md`.
* **What it is**, **Runs on**, **Used by**, **Touches**: what the subject is, where it runs, what
  uses it and what it uses. What it is names the parts and what each does for its user, one line
  each, pointing at the source file, route or command.
* **Gotchas**: traps the code cannot show: ones that span files, or only show at run time. A trap
  at one place in the code is a comment there instead.
* **Removed**: removed code, files or tools an agent may still meet in old docs or history, and
  where they went. "Don't bring it back" belongs in Avoid. With none: "None known".
* `map-check` does not read `docs/map/removed.md` as a card.

## Optional sections

A project switches optional sections on in `docs/map/map.toml`:

```
sections = ["quality"]
```

Names are double-quoted; `#` comments and blank lines are allowed. No file, an empty file or
`sections = []` means none. Switched-on sections take fixed slots on every card, whatever the
order in the file: Avoid after Gotchas, Quality after Removed. A card with a section that is not switched
on fails with the usual "has the sections ..." message. A bad `map.toml` is a `check` problem
(unknown section or key, a section named twice, a line that is not `sections = [...]`).
Avoid needs `map-check` 1.3.0 or later (suite v0.20261202.0): an older `map-check` rejects
`"avoid"` in `map.toml` as an unknown section. A known optional section that is switched off
fails the card with the wrong-sections message.

* **Avoid**: what not to do here on purpose, one bullet each, worded as a rule an agent can
  apply, with a short reason only where it would otherwise be misapplied. Where a project has not
  switched Avoid on, such a rule goes in Gotchas as a line starting `Avoid:`.
* **Quality**: what matters most about the subject, its invariants, the kinds of evidence a change
  to it needs, and what only the owner can check. Invariants are what must keep holding as the
  code changes: everything else on a card describes the system as it is and changes with it. Each
  is one line a person can check, with the issue that introduced it where there is one. Its
  wording is one sentence that states the rule in force, in the present tense, 25 words or fewer;
  a second sentence only for the one exception. The reason and the history are not in it: the
  card's other lines and git hold them. Never test
  file names, run ids or measurements. A new or changed invariant reaches the default branch only
  after the owner has seen it, in a plan report or the pull request. No agent removes or
  loosens an invariant to get its own change through. The **What matters most** line ranks the quality
  profile's attributes for this subject: it is never dropped or reworded to say less, and a card split from one
  that has it carries the part that applies.

Two values stand for "nothing written": "Not assessed" (nobody has looked) and "None known"
(someone looked and found nothing special). Blank lines and HTML comments count as empty; any
other line, a `###` sub-heading included, is content. `check` reports an empty section on any
card, whatever the switch.

## Writing card text

Before writing or rewriting a card, read the example in `examples/`: `sample-card.md`, a complete
card for a service with paths, a workflow, gotchas and invariants, written for an invented project.

* Readers: an agent about to change this part, and the owner checking it. Describe behaviour, not
  implementation: what each part does in a line, and where its code is. The agent reads the code
  when it needs more; text that repeats the code goes stale first.
* Keep only what the code cannot tell: what each part is for, what not to do, traps that span
  files or show only at run time, and the invariants.
* One rule per bullet; nested bullets where they help a person read.
* Issue numbers only, where something was introduced. No dates, no "owner"/"agent" tags, no
  evidence (run ids, timings, counts), no history, no deliberation or trade-off notes, no test file
  names: git history and the issues keep them.
* `[off-repo]` after a claim (before its full stop) means the map audit could not check it against
  the repository (live setting, measured number, fetched binary's behaviour). Only the map audit
  adds or removes it. It is not a link.
* A reason only as a short clause, and only where an agent would otherwise misapply the rule.
* Before keeping a line, ask whether it is already said by the code itself, a comment or docstring
  in it, a skill or agent text, the project's instructions or a card that fits it better (a sibling
  whose subject it is, or a general card such as principles or interface). If so, drop the line or
  link there. If this card is its best home, keep it here and make the other card link to it.
  A prohibition or safety rule stays on the card unless it is written out elsewhere: code that
  merely behaves that way is not enough.
* Another subject's detail goes on its card (check it is there; add it there, short) and this card
  links to it. A general design rule goes on the project's principles or interface card.
* A fault or bug found while writing is not card text: say it in your report.
* A replaced rule is rewritten in place; the old text goes (git history keeps it).

## What a card may say

A card says what the code does now. An undecided
question lives only in its issue: the issue may point to the card, the card never points to the
issue. The branch that acts on a decision updates the card; when the answer is "no change", the card
is already right. A recorded fact that names an issue (a follow-up field in a file, evidence) is not
an undecided question.

## The index

`docs/map/README.md` links every card, grouped by kind (the project chooses the groups), with one
line each. Every card is in the index and every index link is a card. Links between cards are
relative (`[name](name.md)`) and must exist.

## Project-specific checks

The shared check covers only the format above. A project's own rules (what must be on a card,
such as every module or page) are its own checks, run after the shared one; they read cards from
`tools.py run map-check cards --json`.

## Changing the format

A new or renamed section or front-matter field is a format change and the owner's to approve. A
new required section breaks every opted-in project's cards when it installs the next package; an optional one
breaks none that leave it off.
