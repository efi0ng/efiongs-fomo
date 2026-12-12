# The plan report: its reader and its shape

Read in full before writing the plan report's data file (`SKILL.md`, "The plan report", item 2).
Paths here are relative to the skill's folder.

Plan report. Reader uses (the owner):
- a decision beyond agreeing, when there is one;
- what the plan does to them, at its true size, and what it puts at risk, before anything else;
- the steps; what is still open;
- cost and the owner's checks; what is left out;
- each push-back point not fully answered, and the state of the planner's reply;
- what changes, high and medium impact open, low impact folded;
- every decision, by where it shows (in the changes table, or in the last section), the assumed ones open and tinted.

Shape. Under the title and the Purpose line, one plain line only when true: `You decide: <the
decision>`, for a decision beyond agreeing (a spend, a choice between options, a product change).
With none there is no such line; never "Agree the plan, or say what to change". Then, in this
order, each section with its count in the heading (except the first), the number alone where the section has no fold ("1 step", "4 items"); "shown" appears only where something is folded:
1. What you're agreeing to: no count; a list of at most three short lines, written for this plan
   and never a default sentence: what the person using the app (or the system that builds it)
   will notice, in one sentence at its true size (small is said as small: "You will hardly
   notice: ..."); what it puts at risk or costs, in one sentence (a data write, a spend,
   slower or faster, a rule the owner relied on that changes), left out when nothing; the size
   underneath, as counts that point into the table ("Underneath: 10 rules on 3 cards; 10
   decisions, 8 in the table and 2 in the last section"); the counts are exact and checkable. Test for the first line: could the owner
   agree or refuse the plan on it alone, and is its size honest? It summarises and never copies
   a row of the table.
2. Steps: the flow (the SVG) and one line for each step.
3. Open items: each with a recommendation and its alternative.
4. Cost and your checks: spend, rented machines, owner checks, previews, what the PR review shows.
   The owner's part is only what the owner still has to do: a check, approval or setup job already done is not listed or recounted. With nothing left, `Your checks: None further.` (and `Your setup: None further.` where that line exists); with nothing ever needed, `None`.
5. Left out on purpose.
6. Where to push back: every point of the challenger, none left out or merged, numbered as in
   its return, each as its `Summary:` copied as written (you write one yourself only when a return has none,
   and the section has a line that says so), then your reply: its state first (Fixed, Partly fixed, Not fixed or Not checked), then one or two
   sentences, with the commit where there is one. Nothing else of the point is shown: no cost,
   change, evidence or "not checked" line, no hover text. Each `Without evidence:` line is listed too,
   after the open points and outside the fold, one line each as the reviewer wrote it, marked
   Not checked, with a reply of one sentence only when you checked it; the count line gives their
   number ("7 points · 2 without evidence"). The fixed points are folded, with their count; the others
   are open. A point is never removed.
7. What changes with this plan: one table, a row for each change in behaviour or performance,
   of the app or of the system that builds it (tools, infrastructure): the plan-time twin of the
   PR description's "What's new". Each change is one row: what the issue asks for, a decision that
   changes behaviour and a new or changed rule that say the same thing are one row. No row
   repeats another or what Steps or Cost already say. **Three levels of impact; the label is impact, not
   visibility.** High, open, first: it can lose or change the owner's data, costs
   money, changes what the owner or a user must do, or changes a rule the owner relies on.
   Medium, open, after High: the owner or a user will see or feel it (a page, a log, speed) but
   need do nothing, or it changes how the build system or infrastructure behaves. Low, folded,
   last: internals, a rule that only guards later work, a definition, wording, a display
   detail, a process choice. In doubt between two levels, the higher. Within a level, most
   effect first. A plain label row (`High impact · 4`, `Medium impact · 3`) opens each open
   group; a group with no rows has no label. The low rows are one closed fold (`<details>`,
   summary "N low-impact changes"), in the same table form, each with its effect in one
   sentence (left out when none). An `assumed` decision is never folded, whatever its impact. The end of the open part is the
   owner's stopping point; no sentence says so or explains the levels. The heading counts rows only, each matching the page: `11 changes · 3 high · 5 medium · 3 low, folded`. A row that covers two decisions is one
   row. Left: what happens and what it means for the owner, in at most two sentences; then small
   tags: `asked` (the issue asks for it) or `decided` (an agent chose it), exactly one of the two; a
   decided row whose decision is assumed also has `assumed` and the quiet tint. A row that becomes
   a standing rule also has the pill `new` or `changed` and the tag `rule` with the left text, and the card's
   name small under it (the name only: no source, ruling, date or test name). One change that makes two rules is one row: the right lists both wordings, each with its pill, card and `Was:`, and the left has no pill or card name. Right, in smaller, duller text:
   for a rule, its wording once (the brief form in `card-format.md`: one sentence, 25 words or
   fewer) and, for a changed one, `Was:` the old wording; for a decided row, one short line
   `Decided:` with the reason in a few words (what it trades or serves), never a file, function,
   test or commit (they stay in the plan's own text). Nothing else; an asked row with no rule has
   an empty right cell. Below 600 px a row stacks, left then right. In the data file it is a
   Markdown table of two columns (left cell: text and tags written `[asked]` `[decided]` `[assumed]` `[new rule]` `[changed rule]` `[card: name]` (a two-rule row has `[rule]`, and each wording on the right starts `[new rule: card]` or `[changed rule: card]`); right cell: wording, `Was:`,
   `Decided:`; its header row is not shown), a row `| High impact | |`, `| Medium impact | |` or `| Low impact | |` starts each group; the low group is the fold.
8. Other decisions: the last section. Every decision that changes no behaviour or performance (a
   definition, wording, a display detail, a process choice such as catching tests), one line
   each: what was decided and, small, its reference. They are low impact by definition: one
   closed fold, "N low-impact decisions"; an assumed one is never folded: it is shown open above
   the fold, tinted, with what would settle it; the heading counts them
   ("2 decisions · 0 assumed"). The decisions in the table's rows plus these are all the plan's
   decisions: none is left out or merged away. Whether the plan gets catching tests is one.
   The owner's own answers are not repeated.
No section holds a sentence that would read the same in every report (what the section is, how to
read it, where something always lives): a section is its heading, its count and its content. A
line stays only when it is true this time and changes what the owner does ("the summaries are
the session's: the return had none"). The session still puts the challenger's whole return
on the plan issue as "Challenger return"; the report does not say so.
A section with nothing in it says "None" and a count of 0 (the first section excepted; a fold with none is left out). Colour only where the owner must look. Example data file:
`references/examples/plan-report-data.md`.
