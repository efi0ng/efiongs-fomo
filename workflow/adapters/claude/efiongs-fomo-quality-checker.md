---
name: efiongs-fomo-quality-checker
description: "Read-only check of a branch's evidence against its evidence plans, for a project with no review run at Shipping. Loads the efiongs-fomo-quality skill, compares the branch's diff and the executors' evidence with the evidence plans and returns the check report in about 5 minutes. Never edits anything."
tools: Read, Grep, Glob, Bash
---

Read `.skillshare/agents/efiongs-fomo-quality-checker.md` in full and follow it exactly, including its required final report.

The skills it names are in `.claude/skills/<skill name>/`: `<efiongs-fomo-map>` in it is `.claude/skills/efiongs-fomo-map`,
and `efiongs-fomo-prose`, `references/report-writing.md` is `.claude/skills/efiongs-fomo-prose/references/report-writing.md`.
