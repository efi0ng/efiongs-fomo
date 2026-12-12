# fomo-agents

Places the Factory's workflow package (its skills and agents, published as `efi0ng/efiongs-fomo-agents`) for the three harnesses a pod runs, and sets the models a project chooses. It runs as the work user on a dev pod, or on any machine that wants the package.

```
fomo-agents install [--config F] [--ref REF] [--repo URL] [--cache DIR]
fomo-agents check   [--config F] [--repo URL]
```

`--config` is the project's `factory.toml`; without it the nearest one from the current folder upward is used. `--repo` is the package repository (default: the public one); `--cache` the folder the package is cloned into (default: the user cache folder).

## factory.toml

Only the `[agents]` table is read; every other key and table of the file is ignored. Everything in it is optional, and an unknown key inside it is refused with its name.

```toml
[agents]
package = "v1.2.0"            # a release tag vX.Y.Z; absent: the latest release, and the output says which
harnesses = ["claude", "pi"]  # the harnesses the project supports; absent: all. `dev-pod up --harness H` warns for any other H

[agents.claude]
model = "opus"                # the orchestrator's model: the harness's default model
[agents.claude.models]
efiongs-fomo-step-executor = "sonnet"   # agent name -> model

[agents.opencode]             # models are provider/model
model = "openai/gpt-6"
[agents.pi]                   # likewise for pi
```

An agent the table does not name is placed exactly as the package ships it, on the harness's default model; a harness it does not configure gets the package's defaults. A harness outside `harnesses` (when given) gets the defaults too: its `[agents.<harness>]` choices are not applied, and `install` prints a note saying so. `install` still places for all three harnesses.

## Package

Only a release is placed: the tag the file names (refused when the repository has no such tag), or the highest `vX.Y.Z` (compared by number) when it names none. A branch or `main` is refused. `install --ref REF` is the one way to try an unreleased package: a command-line option, never in `factory.toml`, and it prints a warning. The clone is anonymous (`git clone --depth 1 --branch <tag>`; no credential helper, no prompt) and a release already in the cache is reused.

## What `install` places

It reads the skill list, the agent folders and the PI extension from the package's `package.json` (the PI package manifest), so the optional skills that file leaves out are not placed. For each harness, in the work user's own folders and never in the project:

| Harness | Skills | Agents | Default model (settings) |
| --- | --- | --- | --- |
| Claude Code | `~/.claude/skills/` | `~/.claude/agents/` | `~/.claude/settings.json` `model` |
| OpenCode | `~/.config/opencode/skills/` | `~/.config/opencode/agents/` | `~/.config/opencode/opencode.json` `model` |
| PI | `~/.pi/agent/skills/` | `~/.pi/agent/agents/` | `~/.pi/agent/settings.json` `defaultModel` |

(OpenCode's folder follows `$XDG_CONFIG_HOME` when set.) Each agent is the package's file plus that harness's keys: `model:` where one is chosen (quoted when it holds `/` or `:`), and for the agents the package marks read-only (`permission: edit: deny`) Claude Code gets nothing more (the package's own `disallowedTools: Edit, Write` limits it, and its Skill tool stays) and OpenCode a bash allowlist (`git`, `rg`, `fd`, `grep`, `ls`, `cat` and the map launcher's `lookup` at its placed path); PI gets nothing more. So only OpenCode limits bash.

`~/.fomo-agents/placed.json` records the paths placed and, per harness, the default model and the PI extension entry `install` wrote into the settings file. A later `install` that no longer sets them (the model dropped from `factory.toml`, the harness left `harnesses`, the package without the extension) removes only those: the model key only while it still holds the recorded value (a value changed since stays, with a `note:`), and only the recorded extension entry.

The package is cloned into the cache folder under a short hash of `--repo` and the ref, so a fork with the same tag is never served from another repository's clone.

Settings files are merged: every other key stays, and a file that is not valid JSON is refused and left as it is (the rest is still placed; the exit status is 3). For PI the linear skill's `deny-paths.ts` is placed under `~/.pi/agent/efiongs-fomo/` and added once to the settings' `extensions`.

Where the project defines an agent of the same name (`.claude/agents/`, `.opencode/agents/` or `agent/`, `.pi/agents/`) or sets a model in its own settings, the harness takes the project's; `install` says so. The project is only read.

A second `install` removes what the first placed and the new package lacks (the paths are recorded in `~/.fomo-agents/placed.json`, and only paths inside the harness folders are ever removed). A PI extension entry stays in the settings.

## check

`check` (also run at the end of `install`) lists the models the project chose and warns, naming the harness, the agent and the model, for each the harness does not take; the harness's default model is then used. OpenCode and PI are asked (`opencode models`, `pi --list-models`, about 20 seconds each; a timeout or failure is one warning that the models were not checked). Claude Code cannot list: a model is checked against its aliases (`opus`, `sonnet`, `haiku`, `opusplan`, `best`, `default`, `inherit`) and the full-name form `claude-...` (optionally `[1m]`).

## Exit codes

0 done, with or without warnings; 2 a wrong command line; 3 a bad `factory.toml`, an unknown tag, a ref that cannot be cloned, or a write failure (including a settings file that would not be merged). A model a harness does not take never fails the command. Only names are printed; no credential is read.
