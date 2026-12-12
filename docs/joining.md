# Joining

A project adopts the model by installing the workflow package: ten skills, eight agents and the files each harness needs to run them. This page is the install section; the rest of the joining steps follow it.

## Install the workflow

You need [Skillshare](https://github.com/runkids/skillshare) (the commands below were run on 0.38) and `git`, and the project must be a git clone. Everything runs in the project's root, in project mode (`-p`); never use `-g`, which would install for every project on the machine. The commands use no shell syntax, so they read the same in PowerShell, cmd, bash and zsh. Use double quotes, never single ones.

A package release is a tag `workflow/vX.Y.Z`. Put the one you chose in place of `workflow/vX.Y.Z` below. Skillshare reads a repository subpath at a tag as `--branch`.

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

PI needs the `pi-subagents` extension and the project trusted (`/trust`). Skillshare's first `install -p` adds `.skillshare/.gitignore` and a lock file; commit what you want shared. Skillshare may exit with code 107 in PowerShell: judge the install by the files above, not the exit code. The Linear skill's optional PI extension, `.skillshare/skills/efiongs-fomo-linear/pi-extension/deny-paths.ts`, is not wired in by the install; PI loads it only if you register it.

Models are yours: the adapters name none. Add a `model` line to an adapter in `FOLDER/agents/` to choose one. `skillshare sync extras -p` leaves a file you changed alone; only `--force` replaces it.

## Update to a newer release

Run the install commands again with the new tag in place of the old and `--force` (Skillshare refuses a reinstall without it), then the two syncs. The skills and the bodies are replaced by the tag's own; an adapter you did not change is refreshed, and one you changed (a `model` line) is kept until you run `skillshare sync extras -p --force`:

```
skillshare install github.com/efi0ng/efiongs-fomo/workflow/skills --branch workflow/vX.Y.Z --kind skill -p --all --force
skillshare install github.com/efi0ng/efiongs-fomo/workflow/agents --branch workflow/vX.Y.Z --kind agent -p --all --force
skillshare install github.com/efi0ng/efiongs-fomo/workflow/adapters/HARNESS --branch workflow/vX.Y.Z --kind agent -p --all --into HARNESS --force
skillshare sync -p
skillshare sync extras -p
```
