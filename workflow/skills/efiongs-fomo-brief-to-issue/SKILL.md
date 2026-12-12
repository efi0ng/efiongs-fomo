---
name: efiongs-fomo-brief-to-issue
description: "Use when a design brief arrives from Claude Design (or another design tool) with a mockup, screenshots or generated code and must become a plan in Linear: triages the brief, verifies its claims, keeps a minimal reference, ends as a Backlog issue. Triggers: \"here's a prompt and mockup for X\", \"turn this design brief into an issue\", \"Claude Design gave me this\"."
---

# efiongs-fomo: design brief to issue

A design tool produces a brief that reads like a specification but is not one. It was written
without the repo in front of it, by a system whose own runtime differs from ours, against one
sample of data. Roughly a third of a typical brief is genuine intent, a third is content and
visual structure worth following closely, and a third is incidental to the sandbox it was
authored in.

This skill is the step *before* `efiongs-fomo-refinement`. That skill starts at "read the
issue"; this one produces the issue, and the durable reference the plan cites. The project's
`AGENTS.md` names its Linear team key and where durable reference documents go; the client is
`efiongs-fomo-linear`.

## 1. Triage the brief into four buckets before anything else

This is the highest-leverage step. Read the brief once and sort every instruction:

- **Intent**: the user-facing question the feature answers. Almost always sound. Keep.
- **Content structure and copy**: section order, captions, labels, what each chart asserts.
  Usually the most valuable part of the whole brief, because it is the part the design tool
  actually reasoned about. Keep and follow closely.
- **Arithmetic and metric definitions**: keep, but audit (§5).
- **Runtime, wiring and delivery instructions**: how data reaches the component, module format,
  lifecycle hooks, state management, framework idioms. **Discard by default.** These are
  artifacts of the sandbox, not requirements.

Example: a brief specified a dynamic `import()` of an ES-module sidecar loaded from a component's
mount lifecycle, in a repo that emitted one self-contained pre-rendered HTML file and had no
framework at all. None of that instruction survived, and none of it should have. Following it
would have introduced the first client-rendered chart in that codebase to solve a problem the
codebase did not have.

Corollary: if the repo already has a design system, the mockup's inline styles are
*content-structure evidence*, not styles to import. Map them onto existing classes.

## 2. Verify every factual claim against the repo and the real data

A design brief cites field names and figures with total confidence. Treat all of them as
unverified. Two failure modes, both seen:

- **Field names that don't mean what they say.** A brief used `requestDurationMs` as though it
  were a vendor-reported latency. It was derived in that repo as the gap between consecutive
  calls, and neither upstream log contained a latency field at all. Checking it against real data,
  rather than the name, the docstring, or the mockup's usage, found 8 negative values and 20-hour
  maxima, and established that the headline figure the brief asked for was an artefact.
- **Sample outputs presented as constants.** "23,653 calls", "365.6 hours", "91 days" were one
  machine's run. Every number in a design brief is a sample. Compute them; hardcode none. Say so
  explicitly in the plan, because the numbers look authoritative enough that an implementer will
  otherwise paste them into a caption.

This is the usual rule, verify format claims against a real file, not a docstring, prior script,
or this document, applied to briefs. It costs one subagent research task and it is where the
real defects are found.

## 3. Find the architecture collisions and force explicit rulings, before writing the plan

There are usually one or two decisions that change the *shape* of the code rather than its
details. Identify them, state both options with their real costs, and get an explicit ruling. Do
not resolve them silently in either direction.

One brief was emphatic that bucketing must happen in the viewer's timezone at render time, with a
stated rationale about worldwide readers. The repo pre-renders everything server-side. The user
ruled for generation-time bucketing, which deleted about half the brief's complexity. Guessing
either way would have wasted the build.

When an answer overrides the brief, say so in the question itself and label the option as such.
The user is then knowingly overriding a written instruction, which is a different act from
answering a preference question, and it needs to be recorded as a decision, not left as an
inconsistency for the implementer to rediscover.

## 4. Check the cross-cutting concerns the mockup could not know about

A design tool sees one viewport, one colour scheme, one populated dataset. Walk the list the repo
actually supports and note each in the plan:

dark mode, print, no-JS, empty and degenerate data, a window shorter than the chart assumes,
accessibility, a harness/provider that doesn't exist yet.

One mockup shipped a hardcoded five-stop light-mode RGB ramp in a report that had a dark mode a
previous plan spent three passes hardening. Nobody flagged it; it came out of running the
checklist. The fix (drive the ramp from existing design tokens) was cheap at plan time and would
have been a rework after step 4.

## 5. Audit the mockup's logic, and write its bugs down where the implementer will see them

Porting generated logic verbatim imports its bugs. Read it adversarially and record a defect list
*in the reference document itself*, immediately after the code it refers to, not in a separate
file, which drifts.

Recurring classes: assumed input ordering; counts hardcoded to the sample's shape (three 4-week
blocks, exactly two harnesses); percentile or index arithmetic that overruns on small inputs; and
magic numbers derived from one layout.

## 6. Extract the minimum durable artifact immediately

The scratch input is ephemeral and will be gone. Before planning, copy out the least that lets
the work proceed without it, into a real location in the repository (`docs/<feature>/` unless
`AGENTS.md` says otherwise), and keep it to a handful of files: typically one document and a
couple of screenshots as visual targets.

Structure that document as:

1. the brief verbatim,
2. **the amendments that override it**, each with its rationale,
3. mockup markup for content structure,
4. mockup logic for arithmetic, followed by its defect list.

Put the amendments in the same file as the brief and tell readers to read them first. A separate
decisions file gets skipped, and then the brief's overridden instructions get followed because
they are the ones written most confidently. The plan issue links to this document by its path.

## 7. Write the issue, then hand off

Create the plan as an issue in Backlog with the client:
`linear create --team KEY --label LABEL "<plan title>" --status Backlog --priority <level> --description-file <file holding the plan>` (`linear`
as in `efiongs-fomo-linear/references/conventions.md`; `KEY` and `LABEL` are the team key and project label `AGENTS.md` names). The description
is the plan (its shape: `efiongs-fomo-refinement`, "Plan and step descriptions"; the sending and the writing rules: `efiongs-fomo-prose/references/issue-writing.md`), and it stays the plan for its whole life; the owner edits it in Linear. Once it is
created, give it its slug with `linear slug <issue> <team key>-<issue number>-<short-title>`, in
lowercase (it names the branch and the progress log; choose it yourself, without asking). It carries a "Decisions already made (don't re-litigate these)" section with the
§3 rulings and the §1 discards, a "Known traps" section with §2 and §5, the path of the §6
reference document, and a rough step outline. The
sub-issues for the steps are created later, in refinement.

Set the issue's priority (`urgent`, `high`, `medium`, `low`) when creating it: take it from the brief or
the owner, and ask the owner if neither says; do not guess.

If §2 turned up a defect in existing shipped code that the new feature would build on, make
fixing it step 0 and land it as its own commit. Investigating whether data is fit for a new purpose
is a cheap audit of every existing feature sharing that data; expect this to happen and don't let
the fix get entangled with the feature.

Then give the owner the issue id and stop. The issue stays in Backlog until the owner takes it
into `efiongs-fomo-refinement`, which settles the open decisions and creates the steps.
