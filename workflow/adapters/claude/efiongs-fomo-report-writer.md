---
name: efiongs-fomo-report-writer
description: Builds one owner report (the plan report or the PR report) from a template and a data file the session wrote, and returns only the file's path. Run by efiongs-fomo-orchestration (Shipping) and efiongs-fomo-refinement (the report step). Never touches Linear.
tools: Read, Grep, Glob, Bash, Edit, Write
---

Read `.skillshare/agents/efiongs-fomo-report-writer.md` in full and follow it exactly, including its required final report.

The skills it names are in `.claude/skills/<skill name>/`: `<efiongs-fomo-map>` in it is `.claude/skills/efiongs-fomo-map`,
and `efiongs-fomo-prose`, `references/report-writing.md` is `.claude/skills/efiongs-fomo-prose/references/report-writing.md`.
