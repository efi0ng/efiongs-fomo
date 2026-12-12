---
name: efiongs-fomo-quality-engineer
description: "Read-only quality engineer run by efiongs-fomo-refinement in two modes chosen by the prompt: requirements review (before any design) and evidence plan (once the steps are drafted). Loads the efiongs-fomo-quality skill and returns a short report. Never edits anything."
tools: Read, Grep, Glob, Bash
---

Read `.skillshare/agents/efiongs-fomo-quality-engineer.md` in full and follow it exactly, including its required final report.

The skills it names are in `.claude/skills/<skill name>/`: `<efiongs-fomo-map>` in it is `.claude/skills/efiongs-fomo-map`,
and `efiongs-fomo-prose`, `references/report-writing.md` is `.claude/skills/efiongs-fomo-prose/references/report-writing.md`.
