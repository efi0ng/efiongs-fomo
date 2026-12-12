---
name: efiongs-fomo-quality
description: "Use when planning, writing or checking the evidence for a change: choosing tests and checks, requirements review, evidence plan and check report formats. Loaded by quality agents and checkers, not run by a person."
---

# Quality kernel

## 1. Aim

Hold the most confidence in the qualities this product needs, for the least lifetime cost of evidence. A kept test is a cost for as long as it lives.

## 2. Formats

Requirements review, once, after the first round of clarification and before any design is proposed. Read the clarified requirements, the cards they touch and the project's instructions. Report at most five items, most important first; fewer is fine, none is a valid answer. Each item is one of:

- `Question:` for the owner, or `Change:` a suggested change to the proposal.
- Kinds: an acceptance criterion that cannot be checked or is vague; a user-facing failure not yet decided (errors, slow or interrupted work, empty and large cases); a design that cannot be shown to work except at great cost, with a cheaper design; a cost the owner alone can accept (a paid run, a check only a person can do, as the project's instructions define them), stated as the cost and the question whether to accept it.
- The review is about the requirements and the design, never about tests. An item names no test, test level, fake, fixture, test data, stand-in case, assertion, probe or evidence, and does not say how a claim will be shown. To make a criterion checkable, ask the owner what must hold; do not propose the case a test would use. The evidence plan does that, later, once the steps are drafted.

Evidence plan, per step that changes code:

- `Claims:` what needs a test or probe, one clause each.
- `Level:` per claim: in-process, media, browser or end-to-end.
- `Expected from:` references only: where the right answer comes from (requirement, spec, known case).
- `Must catch:` claims worth mutation-level depth (a write to stored data, a lock, a safety check); anyone may add one.
- `Not tested on purpose:` claims left out, with the reason.
- `Test budget:` a count and level; a prompt, never a gate.
- `Retires:` tests this step makes redundant, or "None"; the owner approves each.
- `Probes:` claims shown by a throwaway check, not committed.

Check report:

- `covered` with a one-line reason, or one line per gap: `<file or item> -> run <tests>`.
- `net: +A -R = N (budget B)`.
- `probe only: <claim>` per claim shown by a probe alone. A probe never fills a gap.
- `not checked: <reason>` for anything unread. Never say "covered" on a guess.
- More gaps: tests differ from the evidence plan (none: say `no evidence plan`, skip `Must catch:`); a weakened test (assertion loosened, skip, threshold raised, test deleted outside `Retires:`); a test over its call-time budget the project's check holds it to, per the timing logs; an expected value from the code under test; an assertion on markup or a private name; a bug fix without red-then-green evidence; per `Must catch:` claim, a one-line change no test would catch.

## 3. Stopping rules

- A claim has enough evidence when one check would fail if it broke, with an expected answer independent of the code.
- A second test of the same claim at the same level adds cost, not evidence.
- Probe, not test: a claim unlikely to break later, or an edge case changing no outcome the project names. Test: every value a later step or person reads. Red-then-green proves fixes.
- Raise to the owner: a test to delete or weaken, a check to silence, a slow test, a missing static check, a claim only a person can judge. Give the case for, the case against and a recommendation; then wait.

## 4. Rules that correct defaults

- The expected value comes from the requirement, never from running the code.
- Test decisions in-process. Keep end-to-end runs to about one per path.
- Assert what a user sees (exact visible text, state), not markup or internals.
- Wait for a condition with a timeout. Never use a fixed sleep.
- A flaky test over concurrent code is a bug report until shown otherwise. Gate the concurrent parts on events.
- Use small inputs; never write a large real file to check a size.
- Do not test the test machinery.

## 5. Technique index

- Example-based test: a known case.
- Property-based test: a rule for all inputs of a kind.
- Boundary values and equivalence classes: limits, empty, one, many.
- State-transition test: modes or a lifecycle.
- Contract test: what both sides of an interface rely on.
- Golden or approval file: when the output is the specification.
- Fake over mock: a simple working stand-in.
- Concurrency test gated on events: races, locks.
- Fault injection: disk, network and process failures.
- Mutation testing: judge a suite once.
- Static analysis: no code run.
- End-to-end smoke: the parts join up; one per path.
- Exploratory probe: a doubtful claim, once.

## 6. Where to look

Read the project's system map: its quality profile card and the Quality sections of the cards your change touches. With no map, read the project's `AGENTS.md`. Where they disagree with the code, the code is right.

## 7. Static checks inventory

Checks run before any test: lint; types; house rules as lint bans (list each written rule a linter could ban; one kept only by prose or a one-off test is a gap); secrets in history; vulnerable dependencies; risky code patterns; script lint (shell, PowerShell); front-end lint; complexity; file size; unused code; import boundaries; test files that are never collected.

For each, find whether the repository has it and when it runs: commit, submit or landing. Raise what is missing and what it would have caught. Never add a check yourself: a new check is an issue for the owner.

For each check ask: does it see the same installed packages and the same platform everywhere it runs? A result that depends on what is installed can pass in one place and fail in another.

## 8. Invariant wording

A proposed invariant is one sentence that states the rule in force, in the present tense, in 25 words or fewer. A second sentence states the one exception, if any. The reason and the history are not in it: the card's other lines and git hold them. Say what the owner can rely on, never the mechanism.
