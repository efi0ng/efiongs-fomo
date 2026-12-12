---
description: "Read-only check of a branch's evidence against its evidence plans, for a project with no review run at Shipping. Loads the efiongs-fomo-quality skill, compares the branch's diff and the executors' evidence with the evidence plans and returns the check report in about 5 minutes. Never edits anything."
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

Read `.skillshare/agents/efiongs-fomo-quality-checker.md` in full and follow it exactly, including its required final report.

The skills it names are in `.opencode/skills/<skill name>/`: `<efiongs-fomo-map>` in it is `.opencode/skills/efiongs-fomo-map`,
and `efiongs-fomo-prose`, `references/report-writing.md` is `.opencode/skills/efiongs-fomo-prose/references/report-writing.md`.
