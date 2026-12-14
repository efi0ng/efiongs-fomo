---
paths:
  - cmd/fomo-agents
  - internal/agentcheck
  - internal/agentconf
  - internal/agentpkg
  - internal/agentproject
  - internal/agentrender
---
# fomo-agents

## What it is
Places the workflow package (skills and agents, `agentpkg.DefaultRepo`) into a project's own `.fomo/` folder for Claude Code, OpenCode and PI, with the models the project's `factory.toml` chooses, and starts a harness session on it. Project mode only; `--project` is accepted and ignored, and an unknown flag such as `--ref` is exit 2. Full flags and `factory.toml` keys: `cmd/fomo-agents/README.md`.

* `install [DIR]` (`project.go`): picks the highest release meeting `[agents] package`, clones it, places it, then runs the model check.
* `check [DIR]`: writes nothing; warns for each pointer setting the project should track and does not, for the old Claude plugin source in `.claude/settings*.json`, and for a project skill or agent named like one in `.fomo/` (`internal/agentproject/check.go`).
* `run claude|opencode|pi [-- ARGS]` (`run.go`): places `.fomo/` first only when it is missing, damaged, of an older layout, rendered from other `[agents]` choices or no longer meets `package`, then starts the harness with `.fomo/` loaded and the orchestrator model.
* Packages: `agentconf` reads the `[agents]` table (other tables ignored, an unknown key inside it refused); `agentpkg` lists release tags and clones one shallow and anonymous into the cache; `agentproject` builds and swaps the tree; `agentrender` renders each agent file with the harness's model; `agentcheck` asks the harness which models it takes.
* The placed tree: `.fomo/skills` (every harness), `.fomo/agents` with `.claude-plugin` (Claude Code), `.fomo/pi/agents`, `.fomo/opencode/` (`agents.json` and a fixed plugin) and `placed.json` (release, commit, hash of every file).

## Runs on
The work user on a dev pod, or any machine that wants the package; Linux, macOS and Windows (the `windows` job of `check.yml` tests the placing and fetching packages, which rename folders, hold an OS file lock and compare paths without case).

## Used by
`dev-pod up` downloads it from its own suite's release and runs `install` in each repository whose `factory.toml` has an `[agents]` table ([dev-pod](dev-pod.md)). A project's launcher runs `run`.

## Touches
The project's `factory.toml`, the package repository and the cache folder. In the project it writes only `.fomo/`, `.fomo.lock` and lines in the clone's git exclude file; never the project's own `.claude`, `.opencode`, `.pi` or tracked settings. `opencode models` and `pi --list-models` for the model check.

## Gotchas
* The swap (`.fomo.new` to `.fomo/`, the old one to `.fomo.old`) runs under an OS lock on `.fomo.lock`; a swap killed between its renames is put right by the next run.
* A failed fetch or swap keeps a whole `.fomo/` that still meets `package` (warning, exit 0); otherwise exit 3, and `.fomo/` is never left partial.
* `run` never swaps in a newer release: that is `install`'s job, so sessions already running in the checkout keep their tree.
* PI names a ChatGPT login `openai-codex`: the table's `openai/<id>` is written as `openai-codex/<id>` only when `pi --list-models` lists `openai-codex` models and no `openai` ones. A `.fomo/` placed before the login changed keeps the old names until `install` runs.
* The model check only warns; a model the harness does not take falls back to the harness's default. Claude Code cannot list models, so its models are checked against its aliases and the `claude-...` form.
* Only OpenCode's read-only agents get a bash allowlist; Claude Code and PI get their limits from the package's own agent text.
* Exit codes: 0 done (with warnings), 2 a wrong command line, 3 a bad `factory.toml`, a requirement no release meets, a write failure or a harness that cannot start; `run` otherwise returns the harness's status.

## Avoid
* Writing to the work user's home folders or the project's tracked settings: the pointer settings are the project's, and `check` only names them.
* Placing a branch, `main` or a partial version: only a `vX.Y.Z` release is placed.

## Removed
The home-folder mode (earlier releases) and `--user-settings`: only project mode is left.

## Quality
Not assessed.
