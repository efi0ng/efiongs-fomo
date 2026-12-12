---
name: efiongs-fomo-refinement
description: "Use when the user wants an issue turned into a plan an agent can run without coming back to them: discuss, decide, break into steps, leave it Refined. Also reopens a step of a running plan. Triggers: \"workshop this\", \"refine\", \"quiz me\", \"prep <plan> for orchestration\", \"sequence\", \"break this into steps\"."
---

# efiongs-fomo: refinement

Refinement turns an issue into a plan an agent can run alone. It is a discussion with the owner,
and every decision lands in the issue as it is made. It stays in Linear: no branch, worktree or
progress log (orchestration makes those). Shared conventions (statuses, labels, the client,
slugs) are in `efiongs-fomo-linear/references/conventions.md`; read it first. `linear` below
is the client, as there.

The input is a Backlog issue. A design brief from an external tool goes through
`efiongs-fomo-brief-to-issue` first, which hands off here.

## Starting a subagent

An agent named here is a subagent of the same name. Start it with the harness's own call: in
Claude Code the Agent tool, `subagent_type` set to the agent's name; in PI the `subagent` tool of
`pi-subagents` (the project must be trusted), `agent` set to the agent's name; in OpenCode the task tool,
`subagent_type` set to the agent's name.

## Start

Move a Backlog issue to Todo (`linear status <issue> Todo`): the owner's request to refine it is
the signal that they accept the spend. Add the `refining` label (`linear label-add`; if the team
has none, `linear label-create` it). The plan stays in Todo while it carries it. If the issue has no `Plan slug:` line, choose the
slug yourself and set it with `linear slug <issue> <slug>`; never ask. Its form is
`<team key>-<issue number>-<short-title>` in lowercase kebab case (for example
`abc-26-short-title`).

Then, before any decision, write a `Purpose:` line in the plan description, under the
`Plan slug:` line (never above it): the plan's why, from the owner's words, and the project
principle it serves, where the project's instructions name its principles. If the why is unclear,
it is the first question to the owner. A project with no recorded principles gets the why only.
The Purpose is the measure for every decision below.

## The eight parts

1. **Read.** Read the issue and the code. Check its claims against the repository, not its text.
   Look for duplicate or related issues and fold them in rather than adding more.
2. **Impact scan.** Before anything is proposed, run the `efiongs-fomo-impact-scanner`
   subagent (read-only) with the issue's text, the owner's questions so far and the list of plans
   In Progress. It reads the project's system map (where `AGENTS.md` says it is) and the code and
   answers eight questions, each naming its card or file: what already does this or part of it;
   where it runs; which invariants and Avoid rules apply; what else it meets or shares; what must survive
   the change; which other plan in flight touches the same cards; which recorded interface
   rulings and existing interface patterns the change touches; which of the project's principles apply and what they rule out. Check anything surprising
   against the code yourself. Paste its return unchanged into the plan description as a
   collapsible section above Agent notes (`linear edit --description-file`): a line `+++ Impact scan`,
   the return, then a line `+++`. It is not visible text and not a comment. Anything in the scan
   that changes the plan goes in Decisions, where the owner sees it. Use the answers in
   the proposal and the workshop: reuse what exists before designing something new, and keep the
   invariants and Avoid rules. It always runs, small items included (a small item gets a short scan).
   A project whose `AGENTS.md` names no system map skips it. Anything the scanner marks "not on
   the map" is noted in the plan so the steward adds a card at closing. A card never points at an
   undecided issue (`efiongs-fomo-map/references/card-format.md`, "What a card may say").
3. **Propose.** For large or design-heavy work, write a visual proposal (options, mockup, costs; a page
   goes through `efiongs-fomo-pages`, as `<plan>/mockup.html`; put its link on the issue once
   (`linear link`) and give it to the owner; when nothing was published (exit 3) or `linear link` fails, attach the file
   (`linear attach`))
   after the first round of questions is answered and the quality engineer's requirements review
   (part 4) is folded in. Skip it for small items.
4. **Workshop.** Say what was found and what is recommended. Then ask the open questions a few
   at a time, recommendation first. The question box stays on here; a question that is not asked through it
   ends the message in the format of `efiongs-fomo-linear/references/needs-you-format.md`. After the first round of answers, before the proposal of part 3 (when there is one),
   run the read-only `efiongs-fomo-quality-engineer` subagent (fresh) in requirements-review
   mode with the clarified requirements and the cards the impact scan named (a project with no
   system map passes none; the call still runs). Fold its items into the next questions and the
   proposal. The owner never reads its raw report. Weigh each decision an agent makes both ways against the
   Purpose and the principles: too loose for quality, or more costly or slower than the Purpose
   and the principles justify. Test the owner's own ideas
   properly and push back where they are weak. Say which claims were checked and which are assumptions.
   **The user's path.** When the plan changes anything a person sees or does (pages and windows,
   and the messages, refusals and reports of tools a person runs or reads), walk the user's path
   before the proposal of part 3, or before the breakdown of part 8 when there is no proposal:
   where the user starts; what the user sees in each state, failure and success included; how
   the user recovers from a mistake; the contexts the project's instructions say its users work
   in. A gap about what users see, scope or a trade-off goes to the owner, each with one line of
   context saying where in the feature it arises. A technical gap (how the code does it safely:
   atomic writes, locks, routes, internals) is never a question for the owner: it becomes a
   change to the proposal or a note for the steps.
5. **Trial.** Run trials only where discussion cannot settle it, within a spend cap the owner
   names. Attach the results to the issue.
6. **Setup jobs.** List what only the owner can set up (keys, accounts, buckets, installs). They
   are done before the plan is ready, or the step that needs them carries `needs owner`. Before
   listing a job (remove a key from an `.env`, delete a bucket, install something), check its
   current state yourself (key names only, never print values) and list it only if it is still
   undone, naming the exact file left. In "Owner setup" sections, closing comments and reports,
   say "done" or name what remains.
7. **Record.** Write each decision into the issue's description as it is made, in place with
   `linear edit --description-file`. Date it where it matters. For each decision an agent made,
   record which side it served (quality, or cost and speed), or what it cost on the other. The plan report is built from these decisions and the drafted rules (the quality engineer's `Invariant:` lines): note for each whether it changes behaviour or performance (a row of the report's changes table) or not (its Other decisions), and whether it was asked or decided. Put agent detail (file lists,
   commands, reproductions) in a collapsible Agent notes section at the end.
8. **Break down.** Create the step sub-issues in order
   (`linear create --team KEY --label LABEL "Step N: <title>" --parent <plan> --description-file <file> --status Todo`).
   Every plan gets at least one step, however small. Each step has a "done when". Where the project has a system map, each step also carries a visible `Cards (as of <default-branch commit>):` block from the scan's card guidance: one line per rule that bears on that step, `docs/map/<card>.md, "<heading>": <one-sentence constraint>`, or `No card applies`. A project with no map leaves it out. Steps that rent machines state a spend cap. Say whether a preview and
   owner checks will be needed; the checks go as one comment on the plan, never as issues.
   Size steps so each ends in something independently verifiable and committable. Say which
   decisions, if any, are still the owner's.
   A step that changes code or tests also carries two lines. `Test budget:` says about how many
   tests, at which of the project's test levels (named in `AGENTS.md`). It is a prompt for
   justification, never a gate: nothing fails on it. `Retires:` lists the tests the step makes
   redundant, to delete or merge, or says "None". Listing a test under `Retires:` is where the
   owner's permission to delete or merge it is asked, with the owner present; record the answer
   in the step. The executor deletes or merges only the tests on that line.
   After the steps are drafted, before the plan is Refined, run the quality engineer again
   (fresh) in evidence-plan mode with the drafted steps. Paste each step's plan from its return into a
   collapsible `+++ Evidence plan` section at the end of that step's description, without its `Test budget:`
   and `Retires:` lines: they stay visible in the step. Ask the owner only what is theirs: `Retires:` permissions, spend
   caps, steps to split or add. The owner or any agent may add a `Must catch:` claim. The formats
   are in `efiongs-fomo-quality`.
   Where the project can run a plan's session on a rented pod (its instructions or system map say so),
   write one line in the plan's description now, from the evidence plans: `Dev pod: CPU`, or
   `Dev pod: graphics card (<why>)` when a step's checks run only on one; never none. A job only one
   machine can do (the project's instructions say which jobs those are) is first an issue of its own,
   for after the landing. Failing that, it is the plan's last step, named in a second line
   `This PC: Step N (<what it needs there>)`. Whoever starts the session reads both lines there. Any
   other project leaves them out.
   The same call proposes whether the plan gets **catching tests** (tests run once on the finished
   branch, by the recipe the project's instructions name; they cost money or time, so they are
   not ordinary tests) and on which claims. That is a decision in the refinement
   report, for the owner to confirm or drop; a plan with catching tests takes the full path
   (`Shipping: full`), and the review run orchestration starts at Shipping aims its catching
   tests at those claims.
   On every plan, small ones included, run the read-only `efiongs-fomo-plan-challenger` subagent
   (fresh) after the evidence plans: give it the worktree path, the plan, the plan's `Purpose:` line
   and the project's principles, the steps with their evidence plans, any drafted invariants, the cards, the draft "What you're agreeing to" lines and the high/medium/low-impact split of the changes and decisions. It argues against them (and names, as a point, any row placed too low (a low one that is medium or high, a medium one that is high, an other decision that is not low), and a first line that understates the plan's size) and returns up to
   about seven points, each a claim, its cost, its change and its evidence as references (the form is in its agent file); "none" is a valid answer. Fix what is wrong in
   the plan and steps before the report is shown. Save its whole return as `challenger-return.md` in the disposable
   area and publish it with `efiongs-fomo-pages` (`<plan>/challenger-return.md`), then put its link on the plan issue once
   (`linear link <plan> <url> --title "Challenger return"`), so the full text can be read later. When it is not published or `linear link` fails, attach the file (`linear attach`). A project that does not install the challenger
   uses a fresh read-only general agent with the challenger's brief (its agent file).

**Minimal means full scope.** When the owner asks for "bare minimum" or "minimal" changes and
testing on a ticket, do every point the ticket asks (including its "consider" and "we can"
items) in the least code and the fewest tests; never drop parts of the scope. When scoping, list
every point of the ticket and show how each is met (already done counts, with evidence).
Minimise implementation and tests, not coverage.

Settle every question before the plan is Refined. Orchestration does not stop to ask (it
stops only for money, owner checks and owner setup jobs): an open point it meets, it decides
and records. So ask the owner now, and write each answer into the plan.

Keep sentences short and terms the same throughout, so the owner can read the issue later.
Fold related work into the issue in hand; open a new issue only for work that does not belong to
this plan, and write that issue by `efiongs-fomo-prose/references/issue-writing.md`.

## Plan and step descriptions

Write both by `efiongs-fomo-prose/references/report-writing.md`; they are not rerun.

Plan description. Reader uses (the owner, then every agent that reads the plan):
- the Purpose and the Shipping line;
- what is wrong now, and the owner's own words;
- each decision, by what it means for the owner, then what was decided and its reference;
- what is done when, and what only the owner sets up.

Shape, in order: the `Plan slug:`, `Purpose:` and `Shipping:` lines; `## Problem`; `## Done when`;
`## Decisions` (owner's, then the agent's, each noting the side it served); `## Owner setup` when
there is any; then the `+++ Impact scan` and `+++ Agent notes` sections. Example:
`references/examples/plan-description.md`.

Step description. Reader uses (the executor, the pod review):
- where the change goes and what to do;
- what is done when;
- the `Test budget:` and `Retires:` lines;
- the `Cards` block, then the evidence plan.

Shape, in order: a `Repository:` line, the work as a list, `Done when:`, `Test budget:`, `Retires:`,
`Cards (as of <commit>):`, the `+++ Evidence plan` section. Example: `references/examples/step-description.md`.

## Scaling down

A small bug may need no questions at all: read, check, write the decision, add the step or
steps, done. Skip parts that add nothing; never skip the check against the code, and never skip the impact scan, the quality engineer, the challenger or the report. A small item gets a short scan, short evidence plans, a challenger that keeps to the few points that matter, and a report whose empty sections say "None".

## Reopening a running plan

A step of a plan already running can be refined, or a new one added, under the same rules.
Set the step back to Todo and label it `refining`; orchestration runs only Refined steps, so the
run stops there rather than skipping ahead. A new step is created as a sub-issue and lists last. The client
cannot reorder, so tell the owner if it must run earlier. The run resumes when the label is gone.

## Ready

A plan is **Ready** when every decision is made, the setup jobs are done, the steps exist, the
evidence plans are in, and the owner has agreed the breakdown and has no further comments. Before
the owner agrees, refinement shows the plan report (below). Then, as the last act:

1. Remove `refining` from every issue in the plan.
2. Set the steps and then the plan to Refined (`linear status <plan> Refined --with-steps`) and
   write the ready comment. A Refined plan always has all its steps Refined.

Ready comment (on the plan). Reader uses (the owner; the orchestrator): that the plan is ready;
the number of steps; the path (light or full) and any spend; any owner check or preview the steps
expect; the plan report. Shape: `Ready to orchestrate:` and the plan (key, title, link), then
one line for each of steps, path, owner checks and preview, and `Plan report:` with its link.
Example: `references/examples/ready-comment.md`.

### The plan report

The owner agrees a plan from one report, not from the issue's history. Every plan gets it, with
the challenger's points, whatever its path; there is one template, not a short kind.

**Full path** only when the plan spends money or rents a machine, has catching tests (which
spend), or the owner asks (at any time). Then write the line `Shipping: full` in the plan's
description: orchestration reads that line and nothing else to choose its shipping path. The full
path adds only the catching tests (and the draft PR where the project's shipping needs one for
its cost); the challenger and the report are not part of it. An owner check alone no longer
sets it: the checks are a comment and a preview, which cost nothing. Agent decisions and proposed
invariants do not trigger it either; they go in the PR description on either path.

1. Run the plan challenger (part 8). The report shows each point as the `Summary:` the challenger wrote,
   copied as written, and your reply to it; the rest of the point (cost, change, evidence) stays in the
   the plan issue's "Challenger return", which the report does not mention.
2. Before writing the data file, read `references/plan-report-shape.md` in full: what the owner
   uses the report for, its sections in order and the rules for each (counts, folds, impact
   levels, tags, what is never left out).
   Write the data file: Markdown, in a unique folder in the project's disposable area, not the
   worktree. Then run the `efiongs-fomo-report-writer` subagent with
   `references/plan-report.html`, that file and the example;
   it fills every `{{...}}`, deletes the marker comments and returns only the file's path.
   Do not build the HTML yourself. The file is self-contained: inline CSS and SVG, no script, no
   outside request, no web font.

3. Publish it with `efiongs-fomo-pages` as `<plan>/plan-report.html`, put its link on the plan issue once
   (`linear link <plan> <url> --title "Plan report"`) and give the link to the owner in the Ready comment.
   The page is the record. When no page was published (exit 3) or `linear link` fails, attach the file
   (`linear attach <plan> <file> --title "Plan report"`) as the record.
4. Show the owner the report, answer what they raise in the plan, and rebuild and republish the
   file when it changes: the same link shows the newest version. The owner agrees from the current report.

**Light path** (no `Shipping: full` line): the same report and challenger, no catching tests. A
small plan fills the same template; its empty sections say "None" and a count of 0, so the report
is short by itself.

**When it applies.** From the moment this text is on the default branch, every plan refined or
reopened for refinement gets the challenger and the report, whatever its branch was made from: the
session follows the default branch's text. A plan Refined earlier gets no report retroactively.

If anything is open, the label stays and the issues stay in Todo; say what is left. `needs owner` is different: it means waiting on the owner alone, not under
discussion. When the client cannot do something (reordering sub-issues), say so and leave it to
the owner; do not hold the plan for it unless it matters.
