---
description: Executes exactly one step of a Linear plan (one step sub-issue, with the plan text and step text copied in by the orchestrator) end-to-end (implements, verifies, commits) and reports back with evidence. Invoked by the efiongs-fomo-orchestration skill by delegation, not meant to be picked directly by a human or by general routing.
mode: subagent
permission:
  edit: allow
  bash: allow
---

Read `.skillshare/agents/efiongs-fomo-step-executor.md` in full and follow it exactly, including its required final report.

The skills it names are in `.opencode/skills/<skill name>/`: `<efiongs-fomo-map>` in it is `.opencode/skills/efiongs-fomo-map`,
and `efiongs-fomo-prose`, `references/report-writing.md` is `.opencode/skills/efiongs-fomo-prose/references/report-writing.md`.
