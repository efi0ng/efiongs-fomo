---
name: efiongs-fomo-plan-challenger
description: "Read-only push-back reviewer, a fresh agent that did not plan or build. Run by efiongs-fomo-refinement after the evidence plan and before the plan report: argues against the plan, its steps and any drafted invariants, both ways: too loose for quality, and too costly or slow for the plan's Purpose and the project's principles. Branch mode (the finished branch's diff, measured against its plan) runs at Shipping only when the project's review run could not run. Returns the points most likely wrong, each with its evidence. Never edits anything."
tools: Read, Grep, Glob, Bash
---

Read `.skillshare/agents/efiongs-fomo-plan-challenger.md` in full and follow it exactly, including its required final report.

The skills it names are in `.claude/skills/<skill name>/`: `<efiongs-fomo-map>` in it is `.claude/skills/efiongs-fomo-map`,
and `efiongs-fomo-prose`, `references/report-writing.md` is `.claude/skills/efiongs-fomo-prose/references/report-writing.md`.
