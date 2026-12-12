---
name: efiongs-fomo-orchestration
description: "Use when asked to autopilot, orchestrate or run a Refined Linear plan end-to-end via subagents, from its first step to landing. Triggers: \"orchestrate the plan\", \"run the plan for me\", \"autopilot this plan\", \"run the next plan\". Rules shared with efiongs-fomo-linear/references/conventions.md, read first."
---

# efiongs-fomo: orchestration

Orchestration runs a refined plan from first step to landing, delegating each step to the
`efiongs-fomo-step-executor` subagent and checking its evidence.

Shared conventions (statuses, labels, the client `linear`, the branch, search-never-read-whole,
proportionate verification, the owner's checks; only this session changes Linear; Linear
unreachable: stop and say so) are in `efiongs-fomo-linear/references/conventions.md`. The
project's `AGENTS.md`, or the quality profile it points to, supplies the team key, branch scheme,
landing route, interpreter and verification rules.

**Speed.** Development speed comes first. A command that may take over about a minute runs in the
background with a notification, never a `sleep` or `until ... sleep` loop, here or in a brief.
Nothing in the run is a full suite: the landing's suite is the gate.

**No stopping for questions.** Refinement settled them. Stop only for money, an owner check (for
example a check on a physical device) or an owner setup job. Any other open point: decide, write the decision
and why in the progress log; the PR description lists it by its effect (shipping, step 5).
`stop-on-deviation` (Step 0) stays available when the owner asks.

When you must ask the owner, end the message in the format of
`efiongs-fomo-linear/references/needs-you-format.md`. Never use the question box
(`AskUserQuestion`, OpenCode's `question`), even where the harness offers it: the format is how the owner
sees and answers it.

## Starting a subagent

An agent named here is a subagent of the same name. Start it with the harness's own call: in
Claude Code the Agent tool, `subagent_type` set to the agent's name; in PI the `subagent` tool of
`pi-subagents` (the project must be trusted), `agent` set to the agent's name; in OpenCode the task tool,
`subagent_type` set to the agent's name.

## Start

Run a plan in Refined. None named: list them
(`linear list --team KEY --label LABEL --status Refined --top-level`; never a step alone)
and take the highest priority. A plan in Backlog or Todo, or with decisions left open, is not
ready: send it back to `efiongs-fomo-refinement` and say so. Spend within the steps' caps and
no further; a failed paid run needs the owner's go-ahead before the next (conventions, "Spend").

A plan In Progress whose remaining step is its `This PC` step (a comment on the plan says it waits) is carried on
on the owner's machine: make its worktree from the pushed branch and resume at that step.

First move: make the plan's branch and worktree from the default branch, write the progress log
(`.agent-memories/working/<slug>-progress.md`, on the branch only) with its header (issue, slug,
branch, worktree) and a first dated entry, commit it, and push. Where the project's Git
automation moves the plan to In Progress on that push, leave it; otherwise set it. Comment on
the plan that orchestration started. Give the owner a short progress
note as each step starts and ends, with an estimate for a long one.

Orchestration started (a comment on the plan). Reader uses (the owner; a session that
resumes): the branch, the worktree path and the progress log path; the mode; the path (light or
full), the spend and the owner's checks the plan expects. Shape: the three paths in one line,
then one line with the mode, the number of steps and those facts. Example:
`references/examples/linear-comments.md`.

## Step 0: the deviation-handling mode

The mode governs how the executor handles a plan inaccuracy found mid-step:

- **`continue-and-record`** (default): the smallest reasonable adjustment, the deviation recorded
  precisely, and on; deviations surface in the end-of-run summary.
- **`stop-on-deviation`**: the executor stops at once on any ambiguity or wrong plan assumption,
  changes nothing more and reports the blocker; the run halts and surfaces it.

Use `continue-and-record` unless this run's request asks otherwise; do not ask, and do not carry
a mode over from a previous run. State the mode at the start. In either mode an outright
verification failure (a failing test, a throwing self-test, a leak-grep leak) is blocked, never
"done with a deviation": the mode governs planning inaccuracies only.

## The branch

Run every step in the plan's worktree, never on the branch the plan lands on. No plan branch set:
commit where `AGENTS.md` says.

**A step that works in another repository names its branch after the step's issue, never the
plan's** (for example `wip/<step key>-<short title>`), and so does its pull request title.
Linear's Git automation moves every issue keyed in a PR's branch name with the PR; a plan-named
branch set the plan Done long before it landed, twice. Only the plan's own branch carries the
plan's key.

**The orchestrator never commits while an executor is working:** a branch has one shared index,
and a bookkeeping commit swept up its staged files. Bookkeeping waits for the report.

## The orchestration loop

Keep delegation proportional: send the current step (or exact repair), the constraints, the known
environment and commands and the evidence so far, not a request to redo earlier acceptance; no
unrelated investigation for a small fix. Unresolved required criteria stay
pending, never waived.

Repeat for each remaining step:

1. **Read state**, in the plan's worktree: `linear show` the plan; the step is the first
   sub-issue not Done or Canceled; `linear show` it for its text and criteria; search the
   progress log. Set the step In Progress.
2. **Delegate** to `efiongs-fomo-step-executor` (see "Starting a subagent"). Its prompt is
   self-contained (fresh context; it does not read Linear). Copy in:
   - the exact step description and criteria, the plan's `Purpose:` line (none: say so), the
     full plan-issue sections the step covers, the Step 0 mode and the branch to commit on;
   - the step's evidence plan (the collapsible "Evidence plan" of its description), whole: a bug
     fix shows the new test red against the code before the fix, then green; it pastes the output
     of the time check the project names, run over its own test runs;
   - its `Test budget:` and `Retires:` lines (the budget prompts justification, never a gate);
   - the step's `Cards (as of <commit>):` block. First run
     `git log <commit>..HEAD -- <the named cards>`; for a changed card, re-read that
     heading and update its line. Say the current card and the code win over a line. Without
     the block: name the "Impact scan" cards; the executor reads their Quality and Avoid sections first. No map: leave out;
   - the interpreter and tooling in use, the relevant prior verification, the focused checks this
     change needs and the branch's final gate (no fresh environment or repeated installation for
     an ordinary step or repair), and the relevant `AGENTS.md` conventions excerpt;
   - for a structural check (file size, complexity), never a stopgap: name the seam to split
     along or leave the design to the executor's own rule ("its own module" or "never raise a
     limit" alone steers it to the stopgap);
   - that before reporting it lists the files changed, finds the tests of each changed module by
     searching, including tests that mention what the diff changed besides function names
     (string literals and markup, such as `<svg`; renamed or removed private internals, such as
     `module._jobs`), and runs them, plus at most a few direct-caller tests picked by name (about
     a minute in all).

   Its definition already carries the rest; do not copy it: no full suite or static checks, the
   probe rule, screenshots under `tmp/review/`,
   no Linear and no progress log, background runs, light-check commits, the report-back contract.
3. **Check the report.** Keep each report's **Map handoff** for the steward. A new constraint in it
   goes in the progress log and, before the next step, into the later steps it affects; one that
   needs the owner stops the run. No quality checker runs after a step; Shipping's review covers the
   branch. Do not just trust "done": confirm the evidence satisfies the step's own criteria (a
   required self-test ran and its real output is shown; a fixture or grep ritual was exercised,
   not asserted). A mechanical check of evidence (a long report is searched), not a design
   re-review, with one exception: a change made to get under a structural check (a split "for
   its size", a wrapper made only to lower a complexity count) is listed for the owner as a
   deviation, even when unrecorded. Do not rerun successful commands: check their output and the
   tree they tested, and ask only for missing or invalidated evidence.
   - **A defect in the plan's own work fails the check**, even when every criterion is met and
     the executor lists it only as an observation or a follow-up: anything its verification (a run, screenshot,
     log or test) shows going wrong in code this plan added or changed. Send it back as a
     remediation before the step is Done.
   - **A small defect outside the plan is fixed in the run**, by the rule of
     `efiongs-fomo-linear/references/conventions.md` ("Small faults"). Each is its own
     bounded executor task after the plan's steps and before closing, with its own commit and a
     kept test only where the edge-case rules keep one; the end-of-run summary lists them and
     each issue filed.
4. **Branch on the result.** Blocked, or the check fails: read `references/remediation.md` and
   follow it (an accepted remediation returns here as a success; it sets the attempt limit
   and the one reserved `efiongs-fomo-step-remediator-high` pass; an ineligible, exhausted or
   non-remediable result halts the run). Done, with evidence that checks out: step 5.
5. **Bookkeeping yourself**, after the report and not before: append the step's progress-log
   entry (`efiongs-fomo-linear/references/conventions.md`, "The progress log") and commit it
   (prose-only: no test run); in Linear set the step Done with the step-done comment. A step that
   needs the owner stays In Progress
   with the `needs owner` label, a comment in its shape (conventions, "Labels") and the owner as
   assignee (`linear assign`); the run halts.
   Step-done comment (on the step's issue, written when the step completes, from the executor's
   report; the step's only comment unless it needed the owner, the owner decided something or a remediation pass started).
   Reader uses (the owner; the steward; a later session): the commit; what the step achieved, by
   its effect; the net tests; each deviation from the step text; each decision whose effect is not
   notable; how far the plan is, and the next step. Shape: `Done at <commit>.`, `Outcome:` one or
   two lines, the `Tests:` line of the report, then `Deviations:` with one line for each, or
   `Deviations: none`, then
   `Decisions with no notable effect:` with one line for each, copied from that field of the executor's (or remediator's) report, left out when it says "None", and last `Plan:` the steps done of the total, and the next step (key, title, link), or that this was the last. The
   PR description and the review report have no deviations section; this comment is where they
   live. Example: `references/examples/linear-comments.md`.
6. More steps and no halt: back to 1, same session. A next step that is not Refined (Todo, or
   carrying `refining`) is never run: the run stops there and says so, resuming when it is
   Refined (unlike `needs owner`, which waits on the owner alone).
   A plan on a rented pod with a `This PC: Step N` line: the session runs every other step and
   pushes, says on the plan that Step N waits for the owner's machine, and stops. A session
   there carries on from the pushed branch.

## Shipping

After the last step, read `references/shipping.md` in full and follow it: it is a procedure, so
search-never-read-whole does not apply. Read it in full again after a compaction at or past
Shipping, which runs past submit (the review, the landing watch, the worktree removal).

## End of run

Completed or halted, finish with one consolidated summary of the whole run.
End-of-run summary. Reader uses (the owner): whether the run completed or halted, and where it
stopped; each step with its commit and net tests; every deviation; what was fixed in the run;
what waits on the owner; the state of the plan, the branch and the worktree.
Shape, in order, each part bold, an empty one says "None":
1. **Result**: completed or halted. Halted: the blocking step, why, and any unaccepted partial
   commits. Completed: the landing commit, or the plan In Review.
2. **Steps**: each attempted step, key, title and link, commit hash, one line on the change; for
   a step that changed code or tests, its `net: +A -R = N (budget B)` (the reason when over) and
   its `probe only:` claims.
3. **Deviations**: every one across every step, verbatim enough to audit (assumed, true,
   changed); never smoothed over.
4. **Fixed in the run**: each small defect fixed outside the steps and the review's fixes, with
   its commit; each Backlog issue filed, and why it was not fixed.
5. **Waiting on you**: each issue labelled `needs owner` and assigned to the owner, and what it
   needs; any landed plan left In Review for the owner's checks.
6. **Closed**: the steward's closing commit; the worktree and branch removed, or why they stay.

Last line: that this is the point to review the whole run. Example:
`references/examples/end-of-run-summary.md`.
