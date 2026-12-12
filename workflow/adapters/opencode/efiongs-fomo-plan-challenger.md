---
description: "Read-only push-back reviewer, a fresh agent that did not plan or build. Run by efiongs-fomo-refinement after the evidence plan and before the plan report: argues against the plan, its steps and any drafted invariants, both ways: too loose for quality, and too costly or slow for the plan's Purpose and the project's principles. Branch mode (the finished branch's diff, measured against its plan) runs at Shipping only when the project's review run could not run. Returns the points most likely wrong, each with its evidence. Never edits anything."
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

Read `.skillshare/agents/efiongs-fomo-plan-challenger.md` in full and follow it exactly, including its required final report.

The skills it names are in `.opencode/skills/<skill name>/`: `<efiongs-fomo-map>` in it is `.opencode/skills/efiongs-fomo-map`,
and `efiongs-fomo-prose`, `references/report-writing.md` is `.opencode/skills/efiongs-fomo-prose/references/report-writing.md`.
