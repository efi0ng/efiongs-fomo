---
paths:
  - factory.toml
---
# Principles

## What it is
The owner's standing principles for how the Factory's work is designed, built and checked. The ranking ([quality profile](quality-profile.md)) says what the code must be; a principle says how work is done and checked. Each sits beside the ranking, never above it.

## Runs on
Nowhere: it is read by every planning and building session.

## Used by
Refinement's impact scan, the plan challenger and every session that designs a change.

## Touches
[Quality profile](quality-profile.md) (the ranking and the owner checks).

## Gotchas
* A principle is judged both ways: too loose for quality, and too costly or slow for the plan's purpose.
* `paths` is `factory.toml` only because every card needs an existing path and this card describes no code; a change to it needs a `Card-checked:` line only if it touches a principle. Never list `AGENTS.md`: every edit of it would touch this card.

## Avoid
* Restating a ruling that has a home on another card.

## Removed
None known.

## Quality
* **What matters most:** every entry is the owner's own ruling, and the card stays small enough to read in full before a design.
* **Invariants:**
  * An agent adds or changes a principle only from an owner ruling its plan records.
  * A principle sits beside the quality ranking, never above it.
* **The principles:**
  * **Fast without large quality loss.** Anything run or built without reason is a cost to remove; a check earns its keep and finds the fastest way to show quality is kept.
  * **The simplest design that works.** Accept a small edge-case loss over machinery.
  * **Agent context earns its keep.** Skills, cards and prompts hold only the rules in force, briefly, and what to avoid on purpose.
  * **Cards stay minimal.** A card drops what the code or another card already says and says the rest in fewer words, never saying less.
  * **Test what changes an outcome.** A wrong release, a blocked release or lost data gets a test; other edge cases are avoided by design or fixed without a new test.
  * **Trust like a human team.** Guardrails catch what a person might miss; they are not there to be gamed.
  * **Portable on Windows, Mac and Linux.** Every new change is system-agnostic or supports every system.
  * **Separate identities hold secrets.** A key kept from agents is used only by a service under another identity, never by a program an agent runs.
  * **Secrets are kept out of normal work.** What an agent reads can reach its transcript, so secrets live outside every checkout and are never copied into a worktree or printed.
* **Evidence a change needs:** a diff review and `map-check check` with 0 problems; no tests.
* **Only the owner checks:** every new or changed principle.
