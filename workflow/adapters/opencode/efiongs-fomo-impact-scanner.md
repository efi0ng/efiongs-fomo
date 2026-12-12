---
description: Read-only impact scan for one Linear issue, run by efiongs-fomo-refinement before anything is proposed. Reads the project's system map and the code and answers eight fixed questions (what exists, where it runs, invariants and Avoid rules, what it meets, what must survive, what other plans touch the same cards, which interface rulings and patterns it touches, which of the project's principles apply). Never edits anything.
mode: subagent
permission:
  edit: deny
  bash:
    "*": deny
    "python */efiongs-fomo-map/scripts/tools.py run map-check lookup*": allow
    "git log*": allow
    "git show*": allow
    "git diff*": allow
    "git grep*": allow
    "git ls-files*": allow
    "git branch*": allow
    "rg *": allow
    "fd *": allow
    "grep *": allow
    "ls*": allow
    "cat *": allow
---

Read `.skillshare/agents/efiongs-fomo-impact-scanner.md` in full and follow it exactly, including its required final report.

The skills it names are in `.opencode/skills/<skill name>/`: `<efiongs-fomo-map>` in it is `.opencode/skills/efiongs-fomo-map`,
and `efiongs-fomo-prose`, `references/report-writing.md` is `.opencode/skills/efiongs-fomo-prose/references/report-writing.md`.
