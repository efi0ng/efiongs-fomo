---
paths:
  - docs/map/principles.md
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
* `paths` is the card itself: it describes no code, and `coupling` skips `docs/map/`, so no code change asks for it. Never list `AGENTS.md` or another file: every edit of it would ask for this card.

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
  * **Fast without large quality loss.** The infrastructure operates fast; anything run or built without reason is a cost to remove. Agents do not default to costly "safe" choices. Quality checks earn their keep and find the fastest way to show quality is kept.
  * **The simplest design that works.** Derive state from what already exists rather than adding new stores; accept small edge-case losses over machinery.
  * **Updates between machines go over the broker.** Status, reports and spend shared between machines travel over the pool's broker (NATS), as a pod's reports do through [cistore](cistore.md); a new design never polls for them over ssh. ssh stays for setup, delivering keys and one-off commands (owner, 2026-12-14, FOMO-96).
    * An ssh poll that predates this stays until a change touches it, and is never a precedent.
    * A request and its answer as comments on a pull request through GitHub (`review ask`, [review](review.md)) is not a status poll between machines over ssh: it is the exchange itself, bounded by two time-outs, and carries only a head, a plan key and a fixed reason in the request, and a headline, counts, cost and run id in the answer (FOMO-47).
  * **Agent context earns its keep.** Every token an agent reads through skills, cards and prompts earns its keep: they hold only the rules in force, succinctly, and what to avoid on purpose ([card format](https://github.com/efi0ng/efiongs-fomo-agents/blob/main/skills/efiongs-fomo-map/references/card-format.md)).
  * **Cards stay minimal.** The map caretaker prunes every card it checks on every run, like a gardener trimming leaves as the tree grows, not when a word limit is reached. It drops what the code or another card already says and rewrites a line that uses more words than it needs more simply, never saying less; a line already simple is left alone.
  * **Test what changes an outcome.** A wrong release, a blocked release or lost data gets a test. Other edge cases are avoided by design or fixed without a new test; their catch tests are thrown away once the fix is proved. Rare, harmless ones are accepted, with one card line.
  * **Trust like a human team; the merged commit drives its own testing.** Guardrails catch what a person might miss; they are not there to be gamed.
    * A landing tests the merged commit by the merged commit's own rules; old state (the base branch's files, the tooling release) is only a baseline to compare against.
    * Each pull request runs a safe minimum of tests and the full suite runs on a schedule: a full run on every change is not worth its cost. A miss in scoped testing is fixed quickly when it shows up.
    * Testing ahead of approval never gives unreviewed scripts a write credential.
  * **The Factory stands alone.** A project runs the Factory's tools by the Factory's own commands; it never wraps or re-exports them, and the Factory never names a project. A port may change the command people type; any other change in behaviour is agreed in its plan.
  * **The Factory's code is Go.** No Python in `efiongs-fomo`: its `check` refuses any Python file. `efiongs-fomo-agents` follows once its Python is ported: the suite has the Go pages client and the package's `pages.py` is gone; until then its `tools.py`, its CI scripts and its tests (FOMO-110) are the Python that remains.
  * **Portable on Windows, Mac and Linux.** All tooling stays usable on Windows, Mac and Linux. Parts are not portable yet; every new change is system-agnostic, or supports every system.
  * **Separate identities hold secrets.** Services and agents run as their own system users, never root.
    * A secret kept from agents is readable only by a deterministic service's identity, never an agent's; a key kept from an agent is used only by a service under another user, never by a program the agent runs; no setuid.
    * A credential issued to the agent for its own use is the agent's to use and must not be blocked; the floor below still keeps it out of what the agent prints.
    * The Factory's choice of package release is written as the user who runs the package, never root; the one exception is the machine-wide host file on a pod the daemon or its review desk rents, written once as root before the product's scripts run, so an install by any user there reads it (FOMO-360, decision 3).
    * Rules out: a daemon, a pod job or an agent run as root.
  * **Secrets are kept out of normal work.** The floor on every host: what an agent reads can end up in its kept transcript, so secrets live outside every checkout and anything it reads in normal work, are never copied into a worktree and never printed; deny rules are a backstop.
    * Alone it is not a hard wall: the separate identities add the wall where the host has them.
    * Rules out: a secret copied into a checkout or printed; a Secret Service or keychain for now.
* **Evidence a change needs:** a diff review and `map-check check` with 0 problems; no tests.
* **Only the owner checks:** every new or changed principle.
