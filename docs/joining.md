# Joining

A project adopts the model by installing the workflow package: ten skills, eight agents and the files each harness needs to run them. Read the model and what you supply first, then install.

## The model in five lines

1. A person agrees a plan with an agent; agents build it, test it and submit it as a pull request; the person approves.
2. Plans, steps and their status live in the issue tracker (Linear), not in the repository.
3. Each plan has its own branch and worktree; every change lands through a pull request whose tests report as checks.
4. The skills (`efiongs-fomo-*`) say how a session refines, orchestrates and lands a plan; the agents do one step, scan, review or report.
5. A project describes itself in its own files; the package names no project.

## What the project supplies

* `AGENTS.md`: the Linear team key (and project label, if the team is shared), the branch and worktree scheme, the commit identity and trailers, the interpreter, the verification rules (tests, test levels, disposable test data, static checks), the system map and its check, and how a plan lands (submit command, approval, cleanup). `workflow/templates/AGENTS.md` is a sample for a made-up project.
* `factory.toml`: the team key, in the file the tools read. `workflow/templates/factory.toml` is a sample.
* In Linear: the statuses Backlog, Todo, Refined, In Progress, In Review, Done and Canceled, and the labels `refining`, `needs owner` and `escaped` (and the project label, if any). `check-setup` tells you what is missing:

```
python .skillshare/skills/efiongs-fomo-linear/scripts/linear.py check-setup --team KEY [--label LABEL]
```

  It is read only: it checks that the login works, names what is missing and exits 1, and prints no secret.
* Its check commands (the ones `AGENTS.md` names), run by the project's own pull-request workflow.
* Its own adapters, if it wants them different: an adapter in `FOLDER/agents/` may name a model, tools or permissions.

## What each machine supplies

* Logins: the Linear login (`LINEAR_API_KEY`, or `LINEAR_CLIENT_ID` and `LINEAR_CLIENT_SECRET`, in the environment or a file `SECRETS_FILES` names) and the GitHub access the project's landing needs. Never in a repository.
* Models: the harness's own choice, set in its adapters or its settings.
* Tools: Skillshare, `git`, Python 3 for the clients, and the harness itself.

## Install the workflow

You need [Skillshare](https://github.com/runkids/skillshare) (the commands below were run on 0.38) and `git`, and the project must be a git clone. Everything runs in the project's root, in project mode (`-p`); never use `-g`, which would install for every project on the machine. The commands use no shell syntax, so they read the same in PowerShell, cmd, bash and zsh. Use double quotes, never single ones.

A package release is a tag `workflow/vX.Y.Z` (the first is `workflow/v0.1.0`; the [tags](https://github.com/efi0ng/efiongs-fomo/tags) list the rest). Put the one you chose in place of `workflow/vX.Y.Z` below. Skillshare reads a repository subpath at a tag as `--branch`.

The skills and the agent bodies are the same for every harness:

```
skillshare init -p --targets claude
skillshare install github.com/efi0ng/efiongs-fomo/workflow/skills --branch workflow/vX.Y.Z --kind skill -p --all
skillshare install github.com/efi0ng/efiongs-fomo/workflow/agents --branch workflow/vX.Y.Z --kind agent -p --all
```

Replace `claude` in the first line with `opencode` or `pi` (or a comma list, `claude,pi`). The skills land in `.skillshare/skills/` and the bodies in `.skillshare/agents/`, whatever the harness. A body is the agent's work, with no model or permission: it is not an agent any harness can start.

Then, for each harness you use, its adapters: one thin agent file per agent that says "read and follow the body" and where that harness keeps the skills. In the three commands, `HARNESS` is `claude`, `opencode` or `pi`, and `FOLDER` is `.claude`, `.opencode` or `.pi`:

```
skillshare install github.com/efi0ng/efiongs-fomo/workflow/adapters/HARNESS --branch workflow/vX.Y.Z --kind agent -p --all --into HARNESS --force
skillshare target HARNESS --add-agent-exclude "*" -p
skillshare extras init HARNESS-agents -p --source .skillshare/agents/HARNESS --target FOLDER/agents --mode copy --no-tui
```

A harness added after the first `init` needs `skillshare target add HARNESS -p` before its three commands. Finish with:

```
skillshare sync -p
skillshare sync extras -p
```

What each part is for:

* `--force` on the adapters: Skillshare refuses a second install from a repository it has already installed from; the adapters go into their own folder, so nothing is overwritten.
* `--add-agent-exclude "*"`: stops Skillshare's own agent sync from copying the bodies into the harness's agent folder, where a body would sit beside (or in place of) its adapter. `skillshare sync --all` is then safe too.
* The extra copies the adapters, by their file names (`efiongs-fomo-step-executor.md`), into `FOLDER/agents/`. OpenCode names an agent by its file name; Claude Code and PI by the `name` in the file, which is the same.

Where the files land, for Claude Code (OpenCode and PI the same under their own folder):

| Folder | Holds |
| --- | --- |
| `.skillshare/skills/` | the ten skills (linked into `.claude/skills/`) |
| `.skillshare/agents/` | the eight bodies |
| `.skillshare/agents/claude/` | the eight adapters (copied to `.claude/agents/`) |

PI needs the `pi-subagents` extension and the project trusted (`/trust`). Skillshare's first `install -p` adds `.skillshare/.gitignore` and a lock file; see "Share the install and restore it" for what to commit. Skillshare may exit with code 107 in PowerShell: judge the install by the files above, not the exit code. The Linear skill's optional PI extension, `.skillshare/skills/efiongs-fomo-linear/pi-extension/deny-paths.ts`, is not wired in by the install; PI loads it only if you register it.

Models are yours: the adapters name none. Add a `model` line to an adapter in `FOLDER/agents/` to choose one. `skillshare sync extras -p` leaves a file you changed alone; only `--force` replaces it.

## Share the install and restore it

Skillshare's `.skillshare/.gitignore` leaves the ten installed skills out of git, and the harness folders hold only links and copies, so a fresh clone or a new `git worktree` starts without them. Commit the rest and restore the skills with commands that read the committed config.

Commit `.skillshare/` as it stands after the install: `config.yaml` (the targets with their agent exclusion, the ten skills with their source and tag, the adapter extras), `skills.lock.json`, `.skillshare/.gitignore`, the eight bodies in `.skillshare/agents/` and the adapters in `.skillshare/agents/HARNESS/`. Add the generated folders to the project's own `.gitignore`, one pair per harness (`FOLDER` as above):

```
FOLDER/skills/
FOLDER/agents/
```

In a fresh clone or a new worktree, run in its root (no `HARNESS` or tag is needed; the config holds them):

```
skillshare install -p
skillshare sync -p
skillshare sync extras -p
```

* `install -p` with no source reinstalls every skill the config lists, from its source and tag, into `.skillshare/skills/`.
* `sync -p` links them into each harness's `FOLDER/skills/`.
* `sync extras -p` copies the adapters into each harness's `FOLDER/agents/`.

The bodies, the adapters, the targets and the agent exclusion come back with the clone, so the three adapter commands (`install ... --into`, `target ... --add-agent-exclude`, `extras init`) are not run again. Skillshare restores the skills from its config; the bodies and adapters are plain committed files, so there is nothing for it to restore. A project that does not commit them runs the install commands above again in the clone instead. Tried on Skillshare 0.38.2 with the claude and pi harnesses, in a clone and in a worktree: each harness folder held the ten skills and eight adapters, and every adapter pointed at an existing body.

## Update to a newer release

Run the install commands again with the new tag in place of the old and `--force` (Skillshare refuses a reinstall without it), then the two syncs. The skills and the bodies are replaced by the tag's own; an adapter you did not change is refreshed, and one you changed (a `model` line) is kept until you run `skillshare sync extras -p --force`:

```
skillshare install github.com/efi0ng/efiongs-fomo/workflow/skills --branch workflow/vX.Y.Z --kind skill -p --all --force
skillshare install github.com/efi0ng/efiongs-fomo/workflow/agents --branch workflow/vX.Y.Z --kind agent -p --all --force
skillshare install github.com/efi0ng/efiongs-fomo/workflow/adapters/HARNESS --branch workflow/vX.Y.Z --kind agent -p --all --into HARNESS --force
skillshare sync -p
skillshare sync extras -p
```
