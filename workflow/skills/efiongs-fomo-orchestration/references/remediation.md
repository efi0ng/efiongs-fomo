# Step remediation

Load this procedure only when a step executor reports blocked or its claimed completion does not
satisfy the orchestrator's mechanical evidence check. Remediation is a nested part of the current
orchestration run, not a new one. As everywhere in the efiongs-fomo set, only the orchestrator
touches Linear; executors and remediators report back.

## Invariants

- Never accept a failed verification, waive a completion criterion, or silently skip the step.
- A successful remediation returns to the outer orchestration loop. Continue with the next step
  unless the user explicitly limited the run to the current step.
- A genuine planning deviation under `stop-on-deviation` is non-remediable in this run. Halt and
  surface it as requested.
- Preserve partial commits and unrelated work. Do not amend or rewrite an earlier attempt.
- By default allow at most three remediation attempts after the initial rejected report. An
  explicit user-provided limit overrides this default. Use `efiongs-fomo-step-executor` for
  these attempts.
- Only after three substantive normal remediation attempts and exhaustion of the normal budget,
  consider the single high-capability pass below. It is never the default executor or an
  automatic fourth retry. A lower user limit does not permit early escalation.

## Classify the rejection

Choose one category before delegating:

- **Evidence-only**: the implementation may be complete, but required commands, output, criterion
  mapping, status, or commit details are missing from the report. Resume the same Task session and
  request only the missing verification or evidence. Do not ask it to redo the step.
- **Implementation or verification deficiency**: behavior, tests, or other required work is
  absent, or verification failed. Start a fresh `efiongs-fomo-step-executor` Task so the
  remediation has bounded context and an independent assessment.
- **Non-remediable**: `stop-on-deviation` encountered a genuine planning inaccuracy, the user must
  decide something, or an external prerequisite cannot be repaired in the workspace. Halt the run.

A verification failure makes its attempt unacceptable, but a later remediation attempt may fix its
cause. It must never reinterpret the failure as a deviation or report success without rerunning the
failed gate.

## Build a remediation packet

Scope the repair to the rejection. Reuse the known interpreter and environment and the
unaffected verification evidence; do not repeat installation, browser or other original
acceptance checks unless this repair invalidates them. Use focused checks during the repair,
then the branch's final code gate once the changes are settled. Carry genuinely unresolved
criteria forward explicitly; do not add unrelated investigation to the repair or call pending
evidence passed.

For a fresh Task, provide only the context needed to repair the rejected step:

- The exact step and its completion criteria (copied from its sub-issue).
- The relevant plan sections and deviation mode.
- Existing commits from all attempts and the current repository/worktree state.
- A concise summary of the previous report.
- The orchestrator's exact rejection reasons and each criterion still unproven or failing.
- The current remediation attempt number and limit.
- Relevant `AGENTS.md` conventions and the report the executor's "What you must return" defines.
- The test budget: 0, unless the bug is an outcome the project's verification rules keep a test
  for; a fix for any other bug carries its red-then-green record instead of a kept test.
- Instructions to inspect and extend the existing work, execute no later step, preserve unrelated
  changes, commit only completed remediation work, not touch Linear, and report actual
  verification output.

Do not replay the full conversation, previous prompts, or unrelated plan sections.

## Retry loop

1. Delegate using the classification above.
2. Mechanically check the returned evidence against every original completion criterion and every
   rejection reason. Do not substitute a design re-review.
3. If accepted, record all commits and deviations for the step, do the loop's step 5 bookkeeping
   (progress-log entry, step-done comment, step Done), and return to the outer orchestration loop.
4. If rejected and attempts remain, create a new rejection summary from the latest evidence and
   repeat. Reclassify each time; use the same session only for an evidence-only omission.
5. If the result is non-remediable, record the step as incomplete and halt. If the normal limit is
   exhausted, evaluate the high-capability gate below. If ineligible, unavailable, or already
   used, record the step as incomplete (a progress log entry; the step's sub-issue stays In
   Progress, with a default comment saying why (`efiongs-fomo-prose/references/issue-writing.md`),
   or, when the owner must act, the `needs owner` comment, label and owner as assignee), and
   halt. The end summary must identify each unaccepted partial commit and the unresolved criteria.

## Reserved high-capability pass

`efiongs-fomo-step-remediator-high` uses the strongest model the project configures for it. Invoke it only when **all** of
these conditions hold:

- The same step has three documented, substantive remediation attempts by the normal
  `efiongs-fomo-step-executor`, after the initial rejected execution, and its normal budget is
  exhausted. Each attempt must show an actual approach/investigation and verification results.
  Report-only follow-ups, no-ops, and repeated known failures with no new investigation do not
  count.
- The orchestrator records a concrete, source-/fixture-backed reason to believe a solution remains
  feasible, plus a remaining approach that addresses why earlier attempts failed. Simply
  requesting a stronger model, or assuming a difficult task must be solvable, is insufficient.
- No user decision, unavailable external prerequisite, or `stop-on-deviation` planning blocker
  prevents proceeding. Explicit user limits on the run still apply.
- No high-capability pass has already been attempted on this step. Session resets do not renew it.
- The agent is installed and available to the current session. Do not substitute a differently
  configured agent or claim a model override the delegation tool does not support. If unavailable,
  hand off for restart; do not consume the pass merely by preparing its packet.

Before delegation, append the eligibility decision and attempt ledger to the progress log (and
commit it), and add a comment on the step's sub-issue saying the high pass is starting (a default comment, `efiongs-fomo-prose/references/issue-writing.md`). Record the
high pass as started when actually invoked so an interrupted session cannot silently retry it.
Supply the normal remediation packet plus, for each of the three normal attempts, its Task ID or
durable evidence reference, approach, commands/results, rejection reason, and resulting worktree
state/commits. Include the proposed remaining path and the high agent's full report contract.

Delegate **one** fresh `efiongs-fomo-step-remediator-high` Task, sequentially after the normal
executor has stopped. This is a separate agent definition, not concurrent work on the same step.
It must independently check eligibility before editing. Do not reset the normal retry count or
nest another remediation loop around its result.

Mechanically check its evidence against the original criteria. If accepted, record the
agent/model, eligibility rationale, commands/results, commits, and deviations; return to the outer
loop unless the user limited the run to this pass. Otherwise preserve partial work, record all
unresolved criteria, leave the step's sub-issue open (In Progress, with a default comment), and halt for
user review. Never waive a gate to accept escalation.
