# fomo-agents

Places the Factory's workflow package (its skills and agents, published as `efi0ng/efiongs-fomo-agents`) into a project's own `.fomo/` folder for the two harnesses a pod runs (Claude Code and OpenCode), with the models the project chooses. It has one mode, the project's; the home-folder mode of earlier releases is gone. It runs as the work user on a dev pod, or on any machine that wants the package.

```
fomo-agents install [--config F] [--repo URL] [--cache DIR] [DIR]
fomo-agents check   [--config F] [DIR]
fomo-agents check-package [DIR]
fomo-agents run     claude|opencode [--exe PATH] [--exe-arg A]... [--config F] [--repo URL] [--cache DIR] [-- args...]
fomo-agents model   claude|opencode [--config F]
fomo-agents hook    session_before|session_after [--config F]
fomo-agents fm      setup | claude|opencode [--exe PATH] [--exe-arg A]... [--repo URL] [--cache DIR] [-- hints...]
```

`--project` is still accepted and does nothing: `install` and `check` are project mode with or without it. `--ref` is refused (exit 2): with no home mode there is no way to place an unreleased package.

`--config` is the project's `factory.toml`; without it the nearest one from the current folder upward is used. `--repo` is the package repository (default: the public one); `--cache` the folder the package is cloned into (default: the user cache folder).

## factory.toml

Only the `[agents]` table is read; every other key and table of the file is ignored. Everything in it is optional, and an unknown key inside it is refused with its name.

```toml
[agents]
package = "v1.2.0"            # an exact version (1.2.0 or v1.2.0) or a range (^1.2.0, ~1.2.0, >=1.2.0) by npm's rules: the highest matching release; absent: the latest release. The output says which
optional = ["efiongs-fomo-pm"] # package skills outside the package's own list to place too
harnesses = ["claude", "opencode"]  # the harnesses the project supports; absent: all. `dev-pod up --harness H` warns for any other H

[agents.claude]
model = "opus"                # the orchestrator's model: the harness's default model
[agents.claude.models]
efiongs-fomo-step-executor = "sonnet"   # agent name -> model

[agents.opencode]             # models are provider/model
model = "openai/gpt-6"
```

An agent the table does not name is placed exactly as the package ships it, on the harness's default model; a harness it does not configure gets the package's defaults. A harness outside `harnesses` (when given) gets the defaults too: its `[agents.<harness>]` choices are not applied. `install` still places for both harnesses.

A `[agents.pi]` table, or `pi` in `harnesses`, is a leftover of the PI harness the tools no longer run: `install`, `check`, `run` and `model` print one `warning:` line naming what to remove and go on.

## Package

Only a release is placed: the highest `vX.Y.Z` (compared by number) that meets `package` (refused, naming the releases, when none does), or the highest of all when it names none. A branch, `main` or a partial version such as `1.x` is refused before anything is fetched. An exact version already in the cache needs no network. The clone is anonymous (`git clone --depth 1 --branch <tag>`; no credential helper, no prompt) and a release already in the cache is reused.

## What `install` places

It reads the skill list and the agent folders from the package's `package.json`: its `fomo` key, `{"skills": [...], "agents": [...]}` (folders relative to the package), or, where that key is absent, the `pi` key (`pi.skills`, `pi.subagents.agents`) that packages released before it carry, so the optional skills that file leaves out are not placed unless `optional` names them. Agents are placed per harness with the models `[agents]` names: `model:` where one is chosen (quoted when it holds `/` or `:`). For the agents the package marks read-only (`permission: edit: deny`) Claude Code gets nothing more (the package's own `disallowedTools: Edit, Write` limits it, and its Skill tool stays) and OpenCode a bash allowlist (`git`, `rg`, `fd`, `grep`, `ls`, `cat` and the map launcher's `lookup` at its placed path). So only OpenCode limits bash.

The package is cloned into the cache folder under a short hash of `--repo` and the ref, so a fork with the same tag is never served from another repository's clone. After each install the cache keeps the placed release and the newest others, at most 3 releases of that repository (by version; one used in the last hour is never removed), and removes the older release folders (each renamed away first, so a half-deleted one is never reused) and `.fetch-*` leftovers more than an hour old; a failed removal is a `warning:` line, never a failed install. Other repositories' folders are left alone.

## Project mode

`install` turns no git hooks on. When `factory.toml` has a `[hooks]` table and the clone's hooks are off, it prints one `hooks:` line with the command that turns them on ([hooks](../hooks/README.md)).

`install [DIR]` (DIR comes after the flags; the git top level of the current folder) places the package into `DIR/.fomo/`, so the project's own `.claude/` and `.opencode/` stay its developers'. Nothing goes into the work user's own folders. It writes nothing in the project but `.fomo/`, the empty lock file `.fomo.lock` beside it (it may stay after the run), the launcher in `.fomo-bin/` (below) and, for each of `.fomo`, `.fomo.*` and `.fomo-bin` that no ignore rule covers, one line `/.fomo`, `/.fomo.*` or `/.fomo-bin` in the clone's exclude file (`git rev-parse --git-path info/exclude`, right in a worktree), written before the lock file exists. A project that puts `.fomo`, `.fomo.*` and `.fomo-bin` in its own `.gitignore` gets no exclude lines; `.fomo.*` also covers the swap's `.fomo.new` and `.fomo.old`.

```
.fomo/skills/<skill>/            every harness reads this one tree: the package's skills, plus [agents] optional
.fomo/.claude-plugin/plugin.json, .fomo/agents/    Claude Code (a plugin named fomo)
.fomo/opencode/agents.json, .fomo/opencode/plugin/index.js    OpenCode 2
.fomo/placed.json                the release, its commit and the SHA-256 of every file
```

The agents carry the models and read-only limits of `[agents]`, as above. OpenCode gets them as `agents.json` in OpenCode 2's own form (system prompt, `provider`/`id` model, a permission list) and a fixed plugin that adds them. `[agents.opencode.models]` also takes OpenCode's own subagents `explore` and `general` (OpenCode 2.6.7; `opencode debug agents` lists them): the plugin sets that model on them, as `builtin_agents` in `agents.json`. Without a line they run on OpenCode's own default model, not on the orchestrator's. Any other name that is neither a package agent nor one of those two gets a `note:` and is ignored (`build` and `plan` take the `model` line above). The package's Claude-only keys never reach it, and an agent id the project already defines is left to the project. The orchestrator's `[agents.<harness>] model` is written nowhere but, for OpenCode, `agents.json`'s `primary_model` (the plugin sets it on `build` and `plan`); `run` gives it to Claude Code on its command line. The project's tracked settings and the work user's own are never written. OpenCode finds `.fomo/` through settings the project tracks itself; `install` never writes them (the values are under "Pointer settings"). Claude Code is started with `claude --plugin-dir .fomo`, which registers nothing in the Claude Code home.

The new tree is built beside `.fomo/` and swapped in whole (`.fomo/` to `.fomo.old/`, `.fomo.new/` to `.fomo/`: Windows cannot rename over a folder), under an operating-system lock on `.fomo.lock` in the project's root that a killed run never leaves held. A run that finds the same release and the same content writes nothing; a changed or damaged tree is rebuilt. A swap killed between its renames is put right by the next run. When the release cannot be fetched or the swap is refused and the `.fomo/` that is there is whole and meets `package`, it is kept with a `warning:` line (exit 0); otherwise the run exits 3, and `.fomo/` is never removed or left partial.

## The launcher

After it places `.fomo/`, `install` puts the `fomo` binary of the suite the placed package pins (`.fomo/skills/efiongs-fomo-map/scripts/tools-manifest.json`) at `.fomo-bin/fomo` (`fomo.exe` on Windows) for this machine: fetched into the per-user cache if it is not there, checked against the pin's sha256 (a mismatch is refused, exit 3, nothing placed) and copied. It sits beside `.fomo/`, never inside it: on Windows a folder holding a running program cannot be renamed, and the swap of `.fomo/` renames it. A launcher that is running is renamed aside (`fomo.exe.old-<pid>`, removed by a later install once it has ended). One already holding the pinned sha256 is left alone. A package whose pin has no `fomo` leaves the folder out, with a note. `run` places nothing here.

`GIT_DIR`, `GIT_INDEX_FILE` and `GIT_WORK_TREE`, which a git hook sets, are cleared when the tool starts, before it runs git or starts a harness.

## Run

`run HARNESS [flags] [-- args...]` starts a session of `claude` or `opencode` (any other harness, `pi` included, is refused naming both) in the current project (the git top level of the current folder) with `.fomo/` loaded and the orchestrator model of `[agents.<harness>] model`, so nobody has to remember the flags. Every Factory session starts through it, a person's included. Everything after `--` goes to the harness unchanged, and the project keeps its own flags (permission mode, system prompt, the prompt) in its launcher.

* `.fomo/` is placed first only when it is missing, damaged, from an older layout of the tool, rendered from other `[agents]` choices than the file now holds (an edited model, `optional` or `harnesses`), or no longer meets `package` (all read from `placed.json`; no network): the same placing as `install`, but the model check asks only this harness. A `.fomo/` that meets the requirement is started as it is: a new release in range is `install`'s job, so a release never swaps `.fomo/` under sessions already running in the checkout. The install lock is free before the harness starts.
* Claude Code gets `--plugin-dir <root>/.fomo` and `--model M`. OpenCode gets no flag (its root command takes no `--model`): the placed plugin sets `[agents.opencode] model` (a `:level` suffix as its variant) on OpenCode's two primary agents, `build` and `plan`, so the interactive app, `run` and `mini` start on it. OpenCode's own default model and subagents without a model of their own are left alone; a project whose `opencode.json` sets `model`, or that defines `build` or `plan` itself, keeps its own (a project-defined `explore` or `general` likewise). A model among the passed arguments (`--model X`, `--model=X`, or OpenCode's `-m X`) wins; for Claude Code none is then added. A harness with no model in `factory.toml` gets none.
* Unix: `run` replaces itself with the harness (same process, same terminal; its exit status is the harness's). Windows: the harness is a child on the same console with the real standard handles, and a console control handler reports Ctrl-C, Ctrl-Break and close as handled while `run` waits, so Ctrl-C reaches the harness and `run` outlives it, then exits with the harness's status.
* The harness is the first of its name on the PATH. On Windows an npm `.cmd` shim is read and the program it names is started instead (the `.exe`, or `node.exe` on the script, as a shim cuts a multi-line argument at its first line); a `.cmd` that is no npm shim, a `.bat` and a `.ps1` are refused, naming `--exe`. `--exe PATH` starts that program as given; `--exe-arg A` (repeatable) puts arguments before `run`'s own.
* `run` writes nothing to stdout: its lines (`package:`, `note:`, `warning:` of a placing, and errors) go to stderr, which keeps a harness's own output (`--output-format stream-json`) clean. `--repo` and `--cache` are `install`'s.

## The Floor manager's place

The Floor manager (FM, today the PM) starts from a place of its own, `~/.config/efiongs-fomo/pm/` on every system (its `pm.toml`, `page.md`, `notes.md` and a `.env` that holds only its identity name): neither a product's checkout nor the Factory's source. `fm setup` and `fm` write its `factory.toml` on every run, so they keep the place at the Factory's range and models; no `run` rule applies, because the place is no git top level and `run` still refuses one.

* `fm setup [--repo URL] [--cache DIR]` makes the folder if missing, writes its `opencode.json` (the pointers OpenCode finds `.fomo/` by, as a project tracks them; the Factory's file) and its `factory.toml` (`[agents] package` the Factory's range read from `factory-range.toml` on `main` of the package repository, the manager's skill `efiongs-fomo-pm` as an optional skill, the Factory's orchestrator models), and places `.fomo/` and `.fomo-bin/fomo` there at the highest release in that range. It never writes `pm.toml`, `page.md`, `notes.md` or `.env`, and a second run with no new release changes no file. It ends by naming what is left: the `.env`, `pm.toml`, `settings` and the start line.
* `fm claude|opencode [--exe PATH] [--exe-arg A]... [-- hints...]` refuses with "run fomo-agents fm setup" when the place has no `factory.toml`; writes its `factory.toml` and places the highest release in the range at **each** start (not as `run` does); and starts the harness with the place as its folder, the orchestrator model and the manager's skill invoked with the hints (Claude Code: the prompt `/fomo:efiongs-fomo-pm HINTS`; OpenCode: `--prompt "Load the skill efiongs-fomo-pm and follow it. HINTS"`). When the range or the release cannot be got, it starts on the `.fomo/` the place has, with a warning. Its lines go to stderr, as `run`'s.
* `fm` removes `FOMO_IDENTITY` from the harness's environment, in any spelling (Windows matches names in any case), silently: the place's `.env` is the Floor manager's identity, and a value in the shell would beat it and reach every command the session runs. A place whose `.env` sets no `FOMO_IDENTITY` starts with one warning line naming that file.
* `settings` trusts the place in Claude Code on every run, when it exists, as it does each clone.

## Model check

`install` ends with a check that lists the models the project chose and warns, naming the harness, the agent and the model, for each the harness does not take; the harness's default model is then used. OpenCode is asked (`opencode models`, about 20 seconds; a timeout or failure is one warning that the models were not checked). A harness lists only the providers it is logged in to: a `provider/model` whose provider it lists nothing for is not checked, with one warning per provider saying it is not logged in to it, and an empty listing is one warning that nothing was checked. Claude Code cannot list: a model is checked against its aliases (`opus`, `sonnet`, `haiku`, `opusplan`, `best`, `default`, `inherit`) and the full-name form `claude-...` (optionally `[1m]`).

## Exit codes

0 done, with or without warnings; 2 a wrong command line (an unknown option such as `--ref` or the removed `--user-settings` included); 3 a bad `factory.toml`, a requirement no release meets, or a write failure. `run` returns the harness's own status once it has started, and 3 when `.fomo/` cannot be placed or the harness cannot be started. A model a harness does not take never fails the command. Only names are printed; no credential is read.

`check [DIR]` reads the project and writes nothing; it exits 0 with `warning:` lines. It names each pointer setting the project should track and does not (a present setting with a wrong value counts as missing; a pointer file that is not valid JSON is one warning, and its pointers are not checked): in `opencode.json` `skills` (`./.fomo/skills`) and `plugins` (`./.fomo/opencode/plugin`); A list setting may hold other entries. It warns while `.claude/settings.json` or `.claude/settings.local.json` still holds `extraKnownMarketplaces.fomo` or `enabledPlugins["fomo@fomo"]`, the old Claude Code plugin source: it registers one `fomo` plugin in the user's home for every checkout, so a checkout with no `.fomo/` can load another checkout's. It also names each project skill (a folder in `.opencode/skills`, `.opencode/skill`, `.claude/skills`, `.agents/skills`) and each project agent (`.opencode/agents`, `.opencode/agent`, `.claude/agents`, or `agents`/`agent` in `opencode.json` or `.opencode/opencode.json`) with the name of one in `.fomo/`: OpenCode takes the project's.

## Package check

`check-package [DIR]` reads the package folder `DIR` (default: the current folder), writes nothing and prints one `error: <file>: <problem>` line for each problem; it exits 0 with none, 1 with any, 2 for a wrong command line and 3 for a folder with no `package.json`. It holds the rules the package's own tests held, so what a harness would drop without a word is refused where it is written:

* every agent (`agents/*.md`) and skill (`skills/*/SKILL.md`) header parses as the YAML subset these headers use (`key: value` lines, block scalars, nested maps; a plain value holds no `: ` or ` #` and starts with no YAML indicator; a quoted value is well formed) and has `name` and `description`;
* `package.json` (its `fomo` key, or the `pi` key of an older package) lists every skill folder but the PM (`efiongs-fomo-pm`) and the agent folder `./agents`, and every listed path exists; each skill has a `SKILL.md`;
* an agent has only the keys both harnesses load (`name`, `description`, `mode`, `permission`, `disallowedTools`; `inheritSkills` is still allowed while the package carries it), `name` the file's name, `mode: subagent` and no `bash` rule;
* a path to a skill's file (`<skill>/references/...`, `<skill>/scripts/...`, or a bare `references/...` in the skill's own text) exists, an agent has no bare path, and an agent names no skill folder (`<efiongs-fomo...>`, "skill's folder", `.claude/`, `.opencode/`, `.pi/`, `.skillshare/`, `../`). The skills' `examples` are samples of another project's text and are left out.

## Pointer settings

OpenCode finds `.fomo/` through one file the project tracks; `check` names any setting missing or wrong. A harness started plainly in the checkout then lists the package's skills and agents.

```
opencode.json           {"skills": ["./.fomo/skills"], "plugins": ["./.fomo/opencode/plugin"]}
```

* Claude Code needs no pointer: start it with `claude --plugin-dir .fomo` (from the project's root), and it loads `.fomo/` as the plugin `fomo` (`fomo:<name>`) and writes nothing in the Claude Code home. Run `install` before starting a session: with no `.fomo/` there is nothing to load.
* The orchestrator model is the harness's `--model`, which `fomo-agents run` passes (see "Run"); a harness started plainly uses its own default. A pod session loads `.fomo/` only through `run`, `claude --plugin-dir .fomo` or the pointer settings.

## Version forms

`[agents] package` is an exact version (`1.2.0` or `v1.2.0`), or a range by npm's rules: `^1.2.0` (`^0.1.3` stays within `0.1.x`), `~1.2.0` or `>=1.2.0`. The highest matching release is placed; the `package:` line names it. Absent: the latest release. A version no release meets exits 3 naming the releases, unless a whole `.fomo/` that meets it is kept (see the failure rule above). A `fomo-agents` older than 0.3.0 refuses ranges and `optional` as unknown keys, so a project that uses them needs the release that brought them.

## A Factory host

A machine marked as a Factory host takes the package release from the Factory's range, never from a project's `[agents] package`. The mark is `host.toml` beside `secrets` in the Factory's machine folder (not inside `secrets`); where the user's own is absent, the machine-wide one is read (`/etc/efiongs-fomo/host.toml` on Linux and macOS, `%ProgramData%\efiongs-fomo\host.toml` on Windows). No `.env`, project file or settings lookup changes it.

```
fomo-agents host set [--package VALUE] [--machine] [--keep]
fomo-agents host show
```

`set` writes the file (the machine-wide one with `--machine`, for every user, as root or an administrator); a `VALUE` that is not a version or a `^`, `~` or `>=` range is refused (exit 2) and nothing is written. `--keep` leaves the user's own file as it is when it reads (`host: kept ...`): a Factory set-up's call, so a host's own `package` stands. `show` names the file that holds and its value.

* With no `package` line the host takes the Factory's range: `package` in `factory-range.toml` on `main` of the package repository, the same syntax as `[agents] package`, read at each `install` (a file that cannot be read stops the install with the reason).
* With its own `package` the host takes that, and `install` says in one `note:` which release the Factory's range allows when the host is held below it.
* `install` prints one `range:` line naming the range and its source. A host's version that was withdrawn, or a range nothing meets, fails `install` (exit 3) naming the file and the value; nothing is placed.
* `run` looks nothing up: it keeps a placed tree inside the range `install` last read (kept in the cache folder, `factory-range`) and places one outside it again.

## A fresh machine

Download the suite's release asset `fomo-agents-<os>-<arch>` for the machine (`windows-amd64`, `linux-amd64` or `darwin-arm64`, the three the release builds) from `https://github.com/efi0ng/efiongs-fomo/releases`, check its SHA-256 against the entry for the tool and platform in the same release's `manifest.json`, and put it on the path. Where a project already has a `.fomo/`, its launcher (`.fomo-bin/fomo`, [cmd/fomo](../fomo/README.md)) runs the tool. A clone with none runs the first-download script each release publishes (`first-download.sh`, `first-download.ps1`; the package's [joining guide](https://github.com/efi0ng/efiongs-fomo-agents/blob/main/docs/joining.md) has the commands), which fetches `fomo` the same checked way and runs `fomo fomo-agents install`. `dev-pod up` does this on a pod, from its own suite's release.

The Floor manager's place, on Windows, Mac and Linux alike:

1. With the downloaded `fomo-agents`, run `fomo-agents fm setup`: it makes `~/.config/efiongs-fomo/pm/`, writes its `factory.toml` and places the skills and the launcher there. It touches none of your files.
2. Write what is yours: the place's `.env` with one line, `FOMO_IDENTITY=<name>` (the Floor manager's own identity; agents cannot write it), and `pm.toml` with the paths and keys `pm-check` prints when it is missing.
3. Run `fomo-agents settings --clone DIR` for every clone on the machine, so Claude Code trusts the place (no prompt at the first start).
4. Start it from any folder: `<place>/.fomo-bin/fomo fomo-agents fm claude` (`fm opencode` for OpenCode; `fomo.exe` on Windows; hints go after `--`). `fm setup` prints this line with the place's path. Each start takes the newest release in the Factory's range.

## Harness settings

`settings --clone DIR [--clone DIR]... [--home DIR] [--temp DIR]` runs on the machine itself (a pod's set-up, an account's) and writes the user's Claude Code and OpenCode settings for **every** clone on the machine, the first clone first (a clone not given loses its folders and its trust). `--home` defaults to this user's home, `--temp` to the system's temp folder.

* Claude Code: `~/.claude.json` (`hasCompletedOnboarding`, `theme` only when none, and for each clone `projects.<clone>` trusted, and the Floor manager's place when it exists) and `~/.claude/settings.json` (`permissions.additionalDirectories`, `env.DISABLE_AUTOUPDATER`).
* OpenCode: `~/.config/opencode/opencode.json` (`autoupdate` off, `permission.question` denied, `permission.external_directory`, `instructions` the needs-you format of the first clone, and `model` from the first clone's `[agents.opencode] model` without its `:level`, when it names one).
* The allowed folders are the same list in both: each clone's parent folder, `efiongs-fomo` in the temp folder and each clone's `[account] folders` for this system. The home folder, or a folder that holds it, is refused wherever it comes from (the home folder holds the logins). The Factory owns the whole list: a folder no clone names any more goes from both files. Every key not named above stays, whoever wrote it. No `apiKey` is ever written.
* Each file is replaced whole through a staged file beside it, and not touched when it already says the same. Every file is read and every folder checked first: a file that is not a JSON object, or a refused folder, writes no file at all and leaves each file as it was.

It prints one `changed PATH` line for each file written and then `settings: N of 3 files changed`, or `settings: nothing changed (0 of 3 files)`. Exit 0 done, 2 a wrong command line, 3 a refusal or a write failure.

## Answers for a launcher

A launcher in sh cannot read TOML, so two commands answer it from the project's `factory.toml` (`--config`, else the nearest one upward) and write one line to stdout:

* `model HARNESS` is the orchestrator model of `[agents.<harness>] model` as written, `:level` suffix included (an empty line when the file names none, or when `harnesses` leaves the harness out). The Factory's session launcher checks OpenCode's model list with it.
* `hook NAME` (`setup`, `session_before` or `session_after`) is the command of `[account.<NAME>]` for this operating system, `linux` on Linux and macOS, `windows` on Windows (an empty line when the table, the hook or the command is missing; when the hook is declared for the other system only, the empty line comes with one warning line on stderr naming it). The `[account]` table holds the product's hooks, each with a `linux` and a `windows` command, `[account.setup]` which the account's and the pod's set-up run, and `folders = { linux = [...], windows = [...] }`, the product's extra allowed folders for the harnesses (each an absolute plain path of its system, refused by name otherwise); a key inside it that is no hook, or inside a hook that is no operating system, is refused (exit 3) naming it. The table is no part of `[agents]`: `install`, `check` and `run` ignore it as they ignore every other table.

Exit codes: 0 done, 2 a wrong command line (a harness or hook name that is none), 3 a `factory.toml` that cannot be read.
