# hooks

The Factory's git hooks for any project. The project says it wants them with a `[hooks]` table in its `factory.toml`; it tracks no hook file and copies nothing from another project.

```
hooks on [DIR]                        turn the hooks on for the clone that holds DIR
hooks run <event> [git's arguments]   what a placed hook runs
hooks --version
```

Run them through the launcher: `.fomo-bin/fomo hooks on`.

## Turning them on

`hooks on` writes `pre-commit`, `commit-msg`, `pre-push`, `post-checkout` and `post-merge` into the git folder every worktree of the clone shares. It is run once for a clone; `plan new`, `dev-pod up` and `dev-pod target setup` run it for a project with a `[hooks]` table. `fomo-agents install` never does: it only says when the hooks are off.

It refuses, and writes nothing, when `factory.toml` has no `[hooks]` table, when a hook file there is not the Factory's, or when `core.hooksPath` is set for the clone or a worktree (it names the command that removes it). It needs an ordinary clone, whose git folder is its `.git`.

## What each hook does

| Hook | The Factory's part | Then | A failure |
|---|---|---|---|
| `pre-commit` | gitleaks over the staged changes; the two checks below on the staged files and on who commits | `hooks.pre_commit` | refuses the commit |
| `commit-msg` | private terms in the message | `hooks.commit_msg` | refuses the commit |
| `pre-push` | the same three over the commits no remote has, and over annotated tags | `hooks.pre_push`, once for each pushed ref | refuses the push |
| `post-checkout` (a branch), `post-merge` | places the Factory's files, where `factory.toml` has an `[agents]` table | nothing | warns |

gitleaks 8.30.1 or newer must be on the path, and git 2.36 or newer. A repository's own `.gitleaks.toml`, `.gitleaksignore` and `gitleaks:allow` hold.

Every worktree runs the **main checkout's** launcher and `[hooks]` table, so an old branch is still checked, and a branch cannot try its own hook change by committing it.

## The `[hooks]` table

An empty table is enough for the secret scan and the placing. An unknown key is refused.

| Key | Meaning |
|---|---|
| `private_terms` | `true`: refuse a term of the private list, which `git config aft.denylist <path>` or `AFT_DENYLIST` names (one term a line, any case, `#` starts a comment). No list, or an empty one, refuses. Default `false`. |
| `noreply_identity` | `true`: refuse an author, committer or tagger whose address is not at `users.noreply.github.com`. Default `false`. |
| `[[hooks.pre_commit]]`, `[[hooks.commit_msg]]`, `[[hooks.pre_push]]` | The project's own steps, run in order in the worktree. Each has one key, `run`: a program and its arguments, with no shell. Every step runs, and any that fails refuses. |

One `run` serves all systems. `{main}/.fomo-bin/fomo` names the launcher on Windows too.

| Placeholder | In | Value |
|---|---|---|
| `{main}` | every step | the main checkout |
| `{worktree}` | every step | the worktree git ran in |
| `{message}` | `commit_msg` | the file that holds the commit message |
| `{branch}` | `pre_push` | the remote branch's name; any other ref in full |
| `{commit}` | `pre_push` | the commit that ref will point at |

A brace that is no placeholder is written twice (`{{`, `}}`), as in `[plan]`.

## Example

A made-up product, Tide Tables, keeps its message rules in `commit-rules.toml` and tries its tables before a push:

```toml
[hooks]
private_terms = true
noreply_identity = true

[[hooks.commit_msg]]
run = ["{main}/.fomo-bin/fomo", "map-check", "message", "--rules", "{main}/commit-rules.toml", "--file", "{message}"]

[[hooks.pre_push]]
run = ["go", "test", "./tables"]
```

## A bad release of the hooks

The hooks run the tool of the suite the main checkout pins. In the main checkout, move the pin back:

```
.fomo-bin/fomo pin <last good suite>
```

Never `--no-verify`. This works only for a suite that already has `hooks`: a suite from before it refuses every commit. Removing the Factory's hook files from `.git/hooks` turns the hooks off, and is the owner's decision.
