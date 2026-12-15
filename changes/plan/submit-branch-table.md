PATCH
`plan submit` run from the plan's worktree uses that worktree's own `[plan]` table and key table, not the main checkout's: a branch that adds or changes `[plan]` is submitted with its own, and a stale main checkout is never read.
