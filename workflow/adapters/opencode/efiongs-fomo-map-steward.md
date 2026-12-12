---
description: Closes a plan's bookkeeping on its own branch before landing, run by efiongs-fomo-orchestration. Folds the plan's decisions, gotchas, anti-patterns and removals into the project's system map cards, checks every card the diff touches against the code, and deletes the progress log. Replaces the dated digest. Edits cards and commits; never touches Linear.
mode: subagent
permission:
  edit: allow
  bash: allow
---

Read `.skillshare/agents/efiongs-fomo-map-steward.md` in full and follow it exactly, including its required final report.

The skills it names are in `.opencode/skills/<skill name>/`: `<efiongs-fomo-map>` in it is `.opencode/skills/efiongs-fomo-map`,
and `efiongs-fomo-prose`, `references/report-writing.md` is `.opencode/skills/efiongs-fomo-prose/references/report-writing.md`.
