---
description: "Read-only quality engineer run by efiongs-fomo-refinement in two modes chosen by the prompt: requirements review (before any design) and evidence plan (once the steps are drafted). Loads the efiongs-fomo-quality skill and returns a short report. Never edits anything."
mode: subagent
permission:
  edit: deny
  bash:
    "*": deny
    "git log*": allow
    "git show*": allow
    "git diff*": allow
    "git grep*": allow
    "git ls-files*": allow
    "rg *": allow
    "fd *": allow
    "grep *": allow
    "ls*": allow
    "cat *": allow
---

Read `.skillshare/agents/efiongs-fomo-quality-engineer.md` in full and follow it exactly, including its required final report.

The skills it names are in `.opencode/skills/<skill name>/`: `<efiongs-fomo-map>` in it is `.opencode/skills/efiongs-fomo-map`,
and `efiongs-fomo-prose`, `references/report-writing.md` is `.opencode/skills/efiongs-fomo-prose/references/report-writing.md`.
