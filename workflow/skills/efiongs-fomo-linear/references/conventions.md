# efiongs-fomo: shared conventions

Read by `efiongs-fomo-refinement` and `efiongs-fomo-orchestration`. It says where a plan's
parts live, how to talk to Linear, and how verification stays proportionate. The set
(`efiongs-fomo-*`) is opt-in per project and all or nothing: the skills use each other and the
client in `efiongs-fomo-linear`.

The project's `AGENTS.md` supplies what is project-specific: the Linear team key and project
label, the plan branch scheme and worktree path (for example `wip/<slug>`), the landing route (a
landing script and its accept option, or the pull-request flow: the submit command, the
approval, the daemon that lands, the accept label), the interpreter, how to remove a landed
worktree, and the verification rules.

## Where things live

- **The plan issue**: its description is the plan, for the plan's whole life. The owner edits it
  there. Its first line is `Plan slug: <slug>`, the slug being
  `<team key>-<issue number>-<short-title>` in lowercase (for example `abc-26-cut-colour-tags`).
  Its status says where the plan stands:

  | Status | Meaning |
  | --- | --- |
  | Backlog | written, waiting for later consideration |
  | Todo | chosen by the owner for refinement, in priority order; with the `refining` label a session has it open, without it it waits for one |
  | Refined | the owner has agreed the breakdown and has no further comments: ready to orchestrate with no further round with the owner (Todo used to mean this) |
  | In Progress | in flight: work has started on a branch |
  | In Review | finished, waiting for the owner's go-ahead to land (with pull requests: the PR is open and awaits approval); or landed, assigned to the owner for their checks |
  | Done | landed, with no owner's checks left |
  | Canceled | dropped |

- **Step sub-issues** of the plan issue, titled `Step N: <title>`, created in step order. Each
  one's description is the step text and its "done when". A step is Todo while the breakdown is
  discussed, Refined once the owner has agreed it, and In Progress when it starts. Every refined
  plan has at least one step, however small: orchestration, the executor and the commit trailers
  all work on steps. The
  **next step is the first sub-issue, in the order `show` lists them, that is not Done or
  Canceled.** There is no "Next" line and no "Planned steps" section anywhere else.
- **The progress log**, `.agent-memories/working/<slug>-progress.md`, on the plan's branch. It is
  the dated record only. Its header names the plan issue, the branch and the worktree. It holds no
  plan text and no step pointer. Its reader (a later session, the steward) uses: the commit of each
  step; what was done, by its effect; how it was verified (command, result); the net tests; each
  deviation; each decision made for the owner; each constraint a later step must meet. One entry for
  each step, under the date, in the form of `references/examples/progress-log-entry.md`. Name the
  commit; do not copy the executor's report or its file list. Refinement does not create it; orchestration does. It lives on the
  branch while the plan runs and is deleted at closing, in the closing commit, once what is durable is
  folded into the project's system map (`efiongs-fomo-map-steward`) or, in a project with no
  map, kept in the plan's Linear issue. There are no digests: it never reaches the default
  branch, and git history keeps it.
- **`.agent-memories/plans/`, `.agent-memories/backlog/` and `NEXT-SESSION.md` are not used.** To
  find plans in flight, list the In Progress issues; the plan issue says its branch.
- **The owner's checks** (acceptance criteria only the owner can do, such as a phone check) are
  never issues of their own: they are one comment on the plan issue. Where the project lands
  through pull requests, they happen before approval, on a preview of the branch and at the
  owner's discretion. Otherwise the plan is left In Review, assigned to the owner, to close.
  Owner's checks comment lists only checks still to do: none already done is recounted. Reader uses (the owner): each check, where to do it, and what a pass
  looks like; whether there is a preview and how to open it. Shape: a first line naming the plan
  (key, title, link), a `Preview:` line (how to open it, or `none`), then a numbered list in the
  order to do them: what to do, then `Pass:` what you see. Example:
  `examples/linear-comments.md`.
- **`CHANGELOG.md`** at the repository root, for a project that ships releases: one section per
  version, newest first: what shipped (the plans in it), and what someone deploying or rolling it
  back needs. `AGENTS.md` says who writes a release's section and how it is tagged (a session, or the
  project's landing daemon from change files the plans add).
  Release notes never go in Linear comments, the progress log.

## Owner jobs

Before listing a job only the owner can do (remove a key from an `.env`, delete a bucket, install
something), check its current state yourself (key names only, never print values) and mention it
only if it is still undone, naming the exact file left. In "Owner setup" sections, closing
comments and reports, say "done" or name what remains.

## Labels

- **`needs owner`**: waiting on the owner alone (a decision, a recording, a phone in hand). Add
  it, write a comment saying what is needed, and assign the issue to the owner. Remove the label
  and unassign when it is done.
  `needs owner` comment. Reader uses (the owner): what is needed from them; why the work stops
  without it; what happens when it is done. Shape: three lines, `Needs you:`, `Why:`, `Then:`.
  Example: `examples/linear-comments.md`.
- **`escaped`**: a defect found in work that had already landed. Whoever files one adds this label
  (and the project label), relates it to the plan that introduced the defect when known
  (`linear relate`), and writes one line saying which kind of check would have caught it.
  Executors still never touch Linear.
- **`refining`**: an issue is under discussion, plan or step. It is not a status (there is no "In
  refinement"): the issue stays in Todo while it carries it. `efiongs-fomo-refinement` adds it
  to the plan when it starts and removes it as its last act. Steps are created in Todo and need
  no label while the plan carries it; a step reopened later goes back to Todo and carries it
  itself. Orchestration never runs a step that is not Refined.
- **Spend.** Moving an issue from Backlog to Todo is the owner accepting spend on it, so any plan
  in Refined may be picked up and run. Only the owner does it, or a session the owner asks to
  refine a Backlog issue (that request is the same signal); other agents create issues in
  Backlog. The amount is set at refinement: a step that rents a machine or spends money names
  its cap in the step text, and the owner agrees it with the breakdown. Orchestration spends
  within those caps and no further. A paid run that fails still needs the owner's go-ahead
  before the next one.

## Projects and milestones

A project and its milestones shape the owner's view, so a session creates a project (`project-create`), or
creates or renames a milestone, only when the owner asks, or when refinement agrees it with the owner. When an issue is created in a project that has
milestones (`linear milestones --project NAME`), give it the obvious one (`--milestone`) or ask the owner
which. Refinement keeps a plan's milestone; its steps, created with `create --parent`, get the plan's
project and milestone automatically.

## Talking to Linear

Use the client of `efiongs-fomo-linear` (its `SKILL.md` lists the commands), run from the
project or worktree root. Below, `linear` stands for
`python <efiongs-fomo-linear folder>/scripts/linear.py` (the skill's folder where the project installed it), `KEY` for the team key `AGENTS.md` names, and `LABEL` for the project label it names.

When `AGENTS.md` names a project label (a team may hold several projects' issues), every `list`
and every `create` passes `--label LABEL`, and an issue carrying another project's label is not
this project's: leave it alone. Without such a label, omit `--label`.

- Find plans in flight: `linear list --team KEY --label LABEL --status "In Progress"`. Step
  sub-issues show up in that list too; plan issues are those not titled `Step N: ...`.
- Find plans waiting for refinement: the same with `--status Todo --top-level` (the steps of a
  plan in discussion are left out).
- Find plans ready to run: the same with `--status Refined`.
- Set a plan and all its open steps Refined, steps first: `linear status <plan> Refined --with-steps`.
  Linear's own parent and sub-issue automation covers only Done.
- Read a plan: `linear show <issue>` (description, sub-issues with status, comments).
- At the start of a session, list what is delegated to the agents' login:
  `linear list --team KEY --label LABEL --delegate me`.

Writes to Linear go only through the client. A Linear connector (MCP) logs in as the owner, not
as the agents: use it for reading only. To change a title or description, edit it in place with
`linear edit` (`--description-file` for long text); never cancel and recreate an issue, which
loses its comments. The client cannot reorder
sub-issues: say so to the owner when that is needed, and leave it to them. A step added later
lists last; if it must run earlier, ask the owner to drag it into place.

`owner` in the client is the user the project's `.env` names in `LINEAR_OWNER`; `me` is whoever
the client logs in as, never the owner. The `.env` with the client's login (`LINEAR_CLIENT_ID`
and `LINEAR_CLIENT_SECRET`, or else a personal `LINEAR_API_KEY`) is in the project root, and a
worktree needs it too.

**Only the session that runs the plan changes Linear** (the refining or orchestrating session).
Executors and remediators never do; they report back and that session records the result. If
Linear is unreachable (no key, no network), stop and say so: without it there is no plan text and
no next step, and nothing is worked from memory.

## The branch

Once orchestration starts, the plan's branch and its worktree (named by `AGENTS.md`) are created
before anything about the plan is committed. Every commit for the plan goes on that branch: the
progress log, the code. If its commits run only a light check, run the tests the step touches
yourself. The plan's last step lands it, as `AGENTS.md` describes, before any push. If the
project sets no plan branch, everything happens on the branch `AGENTS.md` says to commit to.

## Search, never read whole

Logs, records, progress logs, diffs and source files over about 200 lines are searched, tailed or
read by line range, never whole. When that misses the cause, the next read is a further bounded
range, never the whole file. Tool output that may be long goes to a file and is searched. Search
with `rg` for content and `fd` for files, with bounded output (`rg -n -m <n> --max-columns <n>`,
`rg -l` for a file list, `fd <pattern> <folder>`); never an unbounded `Select-String`,
`Get-ChildItem -Recurse` or `git grep` (a bounded `git grep` stays allowed). Both `rg` and `fd`
are required wherever these skills run (owner, 2026-12-04). A skill or agent definition a session
must follow is still read in full. Where the harness is PI, the `pi-subagents` package is required
to run these skills' subagents.

## Small faults

The session fixes, in the same branch and pull request, what its own change leaves behind (code,
tests and docs nothing uses any more) and the small, low-risk faults it meets on the way (a stale
doc line, a wrong docstring, a missing check with an obvious answer): an issue costs more to read
than to fix. Each fix follows the project's verification rules like any other change; none
weakens, skips or deletes a test without the owner's permission. Only a fault that needs an
owner decision or a live check, or whose fix is much bigger than the work in hand, becomes a
Backlog issue (`--label LABEL`, written by `efiongs-fomo-prose/references/issue-writing.md`).
The work's report (the end-of-run summary, the PR description) names each fix and each issue
filed, and why it was not fixed.

## Verification stays proportionate

Follow the project's rules (`AGENTS.md`, or the quality profile it points to). Prose-only commits (plans, instructions, progress log)
need a diff, whitespace and consistency review, not a fresh test suite or installation. Reuse
green evidence for an unchanged tested tree; run focused checks while implementing and the
branch's required gate after the final code change. A step runs the tests of the modules it
changed, at most a few tests of their direct callers (about a minute in all), and no static checks; those run once, at submit, and the full test
set at the landing. Any command that may take over about a minute runs in the background with a
notification, never in a `sleep` loop. Reuse the working environment; repeat an
independent installation only when packaging, dependencies or install behaviour changed.

## Writing reports

Every report follows the numbered rules and the form of a report's definition in [report-writing.md](../../efiongs-fomo-prose/references/report-writing.md). Every issue and comment follows [issue-writing.md](../../efiongs-fomo-prose/references/issue-writing.md).
