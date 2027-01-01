# fomo-agents changelog

## 2.4.1

- Built with the module's new requirements (age and terminal input, for `ci-box computer`); nothing in what it does changes.

## 2.4.0

Also reads `settings.<identity>.env` from the Factory's secrets folder, after `secrets.<identity>.env` and winning over it; nothing needs to move.

## 2.3.2

OpenCode's read-only agents may run `map-check lookup` by the Windows launcher name, `.fomo-bin/fomo.exe`, too. An installed project's `.fomo` is placed again (layout 6).

## 2.3.1

A relative `SETTINGS_FILE` or `SECRETS_FILES` path written in a checkout's `.env` is now read from that checkout's folder, not from the folder the command runs in. Absolute paths and paths set in the environment are as before.

## 2.3.0

`install` says so in one line when `factory.toml` has a `[hooks]` table and the clone's hooks are off; it turns nothing on. OpenCode's read-only agents may run `.fomo-bin/fomo map-check lookup` in place of the package's `tools.py`; an already placed `.fomo/` is placed again (layout 5).

## 2.2.1

The Factory's roles move to the newest models of the kind each uses: Claude Opus 5.6, Claude Sonnet 5.6 and GPT-6.3 Astra. `fm` places the Floor manager on `claude-opus-5-6` for Claude Code. The OpenAI prices (`gpt-6.3-astra`, `gpt-6.2-sol`, `gpt-6-luna`) were checked against OpenAI's API pricing page (developers.openai.com/api/docs/pricing) on 2026-12-26 and needed no change.

## 2.2.0

`fomo-agents fm setup` and `fomo-agents fm claude|opencode [-- hints]` give the Floor manager (today the PM) a place of its own, `~/.config/efiongs-fomo/pm/`, and start it there from any folder with its skill invoked.

* `fm setup` makes the place, writes its `factory.toml` (the Factory's range, the manager's skill as an optional skill, the Factory's orchestrator models) and places `.fomo/` and `.fomo-bin/fomo` there at the highest release in the range. It never writes `pm.toml`, `page.md`, `notes.md` or `.env`, and a second run with no new release changes no file. It ends by naming what is left for you: the `.env` with `FOMO_IDENTITY=<name>`, `pm.toml`, `settings` and the start line `<place>/.fomo-bin/fomo fomo-agents fm claude`.
* `fm claude|opencode` refuses with "run fomo-agents fm setup" when the place has no `factory.toml`; otherwise it writes the place's `factory.toml`, places the newest release in the Factory's range at each start (never a newer major; with no network it starts on the `.fomo/` it has) and starts the harness in the place with the orchestrator model, the skill invoked with your hints, and `FOMO_IDENTITY` removed from its environment in any spelling, so the place's `.env` is the session's identity. A place whose `.env` sets no `FOMO_IDENTITY` starts with one warning line.
* `settings` trusts the place in Claude Code on every run while it exists. `run` is unchanged and still refuses a folder that is not a git top level.

## 2.1.0

A Factory host takes its package release from the Factory's range, not from a project. A host marks itself with a `host.toml` file beside `secrets` in the Factory's machine folder (the user's own, else `/etc/efiongs-fomo/host.toml` on Linux and macOS or `%ProgramData%\efiongs-fomo\host.toml` on Windows). `fomo-agents host set [--package VALUE] [--machine]` writes it and `host show` prints it; a value that is not a version or `^`, `~`, `>=` range is refused (exit 2) and nothing is written.

* `install` on a host places the highest release in the host's range whatever the project's `[agents] package` says, and prints one `range:` line naming the range and where it came from. With no `package` line in the host file the range is the Factory's: `factory-range.toml` on `main` of the package repository (`package = "^5.0.0"` today), read at each `install`; a file that cannot be read stops the install with the reason. With its own `package` the host takes that, and gets one `note:` naming the highest release in the Factory's range when it is held below it.
* A host's exact version that was withdrawn, or a range no release meets, fails `install` (exit 3) naming the file and the value; nothing is placed and no kept tree stands in.
* `run` keeps its rule of never swapping in a newer release and looks nothing up at a start: a placed tree inside the range `install` last read is kept; one outside it is placed again.
* Without a host file nothing changes: the project's `[agents] package` decides.
* On a host, `install` and `run` do not read the project's `[agents] package`, so a malformed value there no longer stops them. On a Factory host the project's `[agents] package` is not decoded at all (any TOML type); a blank host `package` is no choice of the host's own.

`host set --keep` writes nothing when a host file of the lookup (the user's or the machine-wide one) already holds a choice (`host: kept <file>: ...`): a Factory set-up's call, so a host's own `package` stands and no per-user file shadows a machine-wide choice. A host file that does not parse stops it with its path and the error.

## 2.0.0

`fomo-agents` stops running, placing and checking PI; it supports Claude Code and OpenCode.

* `run pi` and `model pi` are refused (exit 2), naming `claude` and `opencode`. `install` no longer writes `.fomo/pi/agents`, `check` no longer asks about `.pi/settings.json` or `.pi/...` project names, and the model check no longer runs `pi --list-models`. The placed layout is now 4, so the first `run` or `install` places `.fomo/` again, without the PI folder.
* A `[agents.pi]` table, or `pi` in `agents.harnesses`, in `factory.toml` is no longer read: `install`, `check`, `run` and `model` print one `warning:` line naming what to remove, and go on. Remove it from the file. If `pi` was the only entry in `agents.harnesses`, the list is now empty, and an empty list means all harnesses: the `[agents.claude]` and `[agents.opencode]` choices are then placed. Set `harnesses` to what the project runs.
* The package's list of skills and agents is read from the `fomo` key of its `package.json`, `{"skills": [...], "agents": [...]}`; where that key is absent the `pi` key of packages released so far is read, so they still install.
* `check-package` no longer asks for the PI extension or for `inheritSkills: true` in each agent (a file that carries it still passes), and accepts either manifest key.
* The project's own `.pi/` is never written or removed; delete any `.pi/settings.json` pointers the project tracked for `.fomo/` yourself.

## 1.7.1

No change in what it does: it imports packages whose names and settings moved with the rename of map-audit to map-caretaker.

## 1.7.0

The default folders are the Factory's own, under one machine folder (`efiongs-fomo` in the local app data folder on Windows, in the user config folder elsewhere); an older folder is used while it exists and the new one does not. Downloaded programs start afresh in the Factory's cache folder. `AFT_CACHE` and every path setting still win.

`settings` also writes Read and Edit deny rules for the base's `secrets`, `logins`, `ci`, `backup`, `keys` and `state` folders into Claude Code's (`permissions.deny`) and OpenCode's (`permission.read`, `permission.edit`) user settings, in the running system's path form. It adds its own entries and keeps every other key and the person's own rules; a second run changes nothing. Run `settings` again on a pod or target account to get them.

With no cache folder (no home folder) it stops and says to give `--cache DIR`.

OpenCode's settings file is under `XDG_CONFIG_HOME` when this account sets it. A file that already has the current `permissions` list gets the Factory's rules appended to that list (not the superseded `permission` map). The person's `permission.read` and `permission.edit` rules keep their order and the Factory's come last, so they win.

## 1.6.2

The git program it starts to list the package tags gets no console window of its own when the tool runs without a console.

## 1.6.1

The suite's shared dependency list changed (the Monitor's window libraries were added), which gives every tool a new version number. What this tool does has not changed.

## 1.6.0

`hook setup` prints the product's `[account.setup]` command for this system. `[account]` takes `folders = { linux = [...], windows = [...] }`, the product's extra allowed folders (absolute plain paths, refused by name otherwise).
`settings --clone DIR... [--home DIR] [--temp DIR]` writes Claude Code's and OpenCode's user settings on the machine itself: the same allowed folders in both (each clone's parent, `efiongs-fomo` in the temp folder, each product's `[account] folders`), the home folder refused. Keys it does not own stay.
The OpenCode model check runs `opencode models --standalone`: without it OpenCode 2 starts its managed service on a fixed port and the listing fails where another OpenCode runs.

## 1.5.0

New `fomo-agents model HARNESS` and `fomo-agents hook session_before|session_after`, which answer a launcher that cannot read TOML: the first prints `[agents.<harness>] model` as written, the second the command of `[account.<hook>]` in the project's `factory.toml` for the operating system (`linux`, or `windows` on Windows), one line each, empty when none. `[account]` is the product's table of hooks for the Factory's session launcher (`session_before`, `session_after`, and `setup`, which only the account's set-up reads); `install`, `check` and `run` ignore it as they ignore every table but `[agents]`.
A hook declared for the other operating system only gives its empty line with one warning line on stderr, so a launcher passes the warning on.

## 1.4.0

`fomo-agents check-package [DIR]` checks a package folder against the format `fomo-agents` reads and writes nothing: the agent and skill headers (the YAML subset they use, `name` and `description`), `package.json` (every skill but the PM, `./agents`, the extension, all existing), the agent keys (the shared set, `name` the file's name, `mode: subagent`, `inheritSkills: true`, no bash rule) and the bundled-file paths (they resolve; an agent names no skill folder). It prints one `error:` line for each problem and exits 1 on any. These are the rules the package's own Python tests held.

## 1.3.1

Rebuilt only: the module's `go.mod` and `go.sum` gained `modernc.org/sqlite` for `model-use`, and both are part of every tool's source hash. Nothing changes in this tool.

## 1.3.0

`install` places the pinned suite's `fomo` for the machine at `.fomo-bin/fomo` (`fomo.exe` on Windows) in the project, checked against the pin's sha256, beside `.fomo/` and never inside it: a launcher that is running is renamed aside, so the swap of `.fomo/` never meets a running program on Windows. `.fomo-bin` gets the same git exclude line as `.fomo`. A package whose pin has no `fomo` yet is installed with a note and no launcher. `GIT_DIR`, `GIT_INDEX_FILE` and `GIT_WORK_TREE` are cleared at start, so a run from a git hook acts on the project it names.

## 1.2.0

Where PI is signed in with a ChatGPT login only (provider `openai-codex`, no `openai`), `install` and `run pi` give PI `openai-codex/<id>` for each `openai/<id>` that `factory.toml` names for it: in the placed PI agents and in `run pi`'s `--model`. With an `openai` login, or when `pi --list-models` fails, the names stay as written. `factory.toml` still names each model once, as `openai/<id>`. The placed layout is now 3, so the first `run` or `install` after upgrading places `.fomo/` again.

## 1.1.2

The model check no longer calls a model wrong when the harness has no login for its provider: it warns once per harness and provider that those models are not checked because the harness lists none for that provider (not logged in), and an empty listing says the harness is not logged in to any provider.

## 1.1.1

`install` and `run` no longer place `.fomo/` again because Python wrote bytecode beside the placed scripts: `__pycache__/` folders and `*.pyc` files are left out of the check that the tree is whole and unchanged, and are never placed from the package. Importing the placed `tools.py` or `linear.py` with plain Python is safe; the `sys.dont_write_bytecode` workaround is no longer needed. Any other extra or changed file still makes the next run place the tree again.

## 1.1.0

OpenCode, the interactive app included, now starts its `build` and `plan` agents on `[agents.opencode] model` when started with `fomo-agents run opencode`: the placed plugin sets it from `agents.json` (new `primary_model` field). `run opencode` no longer adds `--model` (nor the stderr note that it could not). OpenCode's own default model and subagents without a model of their own are left alone. A project whose `opencode.json` sets `model`, or that defines `build` or `plan` itself, keeps its own. The tree layout number is now 2: an existing `.fomo/` is placed again by the next `run` or `install`. A model after `--` still reaches OpenCode untouched. `[agents.opencode.models]` now also takes OpenCode's built-in subagents `explore` and `general`: the plugin sets that model on them (without a line they run on OpenCode's own default model, not the orchestrator's); any other name that is not a package agent still gets a `note:`. A project that defines `explore` or `general` itself keeps its own. Claude Code and PI are unchanged.

## 1.0.0

`fomo-agents` has one mode, the project's `.fomo/` folder; the home-folder mode is removed, so `install` and `check` are project mode with or without `--project` (still accepted, and does nothing). Nothing is placed in the user's own harness folders any more, and the home-folder record `~/.fomo-agents/placed.json`, the PI extension entry and the deny-paths copy are no longer written or taken back. `--ref` stays refused (exit 2), and with the home mode gone there is no way to place an unreleased package until a branch or ref can be placed into `.fomo/`.
Claude Code: `.fomo/` is now a plugin folder with `.claude-plugin/plugin.json` (`{"name": "fomo"}`) in place of the generated `marketplace.json`; start it with `claude --plugin-dir .fomo` (skills and agents keep their `fomo:<name>` names). That registers nothing in the Claude Code home, so one checkout can no longer load another's package, and the project needs no `extraKnownMarketplaces`, `enabledPlugins` or `env.CLAUDE_CODE_SYNC_PLUGIN_INSTALL` settings. `check` drops the three Claude Code pointers, keeps the five OpenCode and PI ones and the shadow check, and warns while `extraKnownMarketplaces.fomo` or `enabledPlugins["fomo@fomo"]` is still in `.claude/settings.json` or `.claude/settings.local.json`: either brings the shared-registration problem back, so remove it.
Changes to know: the home mode's leftovers are not cleaned by this release (pods are rented and go away). On a machine that ran the home mode, delete by hand: `~/.claude/skills/efiongs-fomo-*` and `~/.claude/agents/efiongs-fomo-*`; the OpenCode folders `skills` and `agents` the tool placed under `~/.config/opencode` (`$XDG_CONFIG_HOME/opencode`); `~/.pi/agent/skills` and `~/.pi/agent/agents` likewise, with `~/.pi/agent/efiongs-fomo/` and its `extensions` entry in `~/.pi/agent/settings.json`; and `~/.fomo-agents/placed.json`. The `[agents]` keys, the `package:`, `note:` and `warning:` output lines and the exit codes 0, 2 and 3 are unchanged. `--user-settings` is removed (exit 2): `fomo-agents` writes nothing in the user's own harness settings, and the orchestrator model `[agents.<harness>] model` no longer produces a `note:` line saying it is not applied; `run` passes it.
New: `fomo-agents run claude|opencode|pi [--exe PATH] [--exe-arg A]... [--config F] [--repo URL] [--cache DIR] [-- args...]` starts a session with `.fomo/` loaded and the orchestrator model of `[agents.<harness>] model`, from the project's git top level. It places `.fomo/` first only when it is missing, damaged, in an older layout, rendered from other `[agents]` choices or no longer meets `package` (no network otherwise), then starts the harness: Claude Code with `--plugin-dir .fomo --model M`, PI with `--model M`, OpenCode with `--model M` after its `run` or `mini` command (a `:level` suffix as `#level`; OpenCode 2's root command takes no `--model`, so with no such command the model is left out and a line on stderr says so). A model among the arguments after `--` wins. `run` writes nothing to stdout. On Mac and Linux it replaces itself with the harness; on Windows it starts the harness as a child on the same console and passes Ctrl-C, Ctrl-Break and close through to it, reading an npm `.cmd` shim to start the program it names (any other `.cmd`, `.bat` or `.ps1` is refused: give `--exe`). It exits with the harness's status, or 3 when `.fomo/` cannot be placed or the harness cannot be started.
Also: `placed.json` now records a layout number and a hash of the `[agents]` choices (models, `optional`, `harnesses`) it was rendered from. A `.fomo/` from fomo-agents 0.3.0 (no layout number) is placed again by the next `install` or `run`, as is one rendered from an older `[agents]` table: `run` notices an edited `factory.toml` without an `install`. A second `run` that waited for the lock finds the tree placed and leaves it. An OpenCode agent model written `provider/model:level` goes into `agents.json` as the model plus a `variant` (the plugin passes it on); with the level left in the id, OpenCode did not know the model and used its default one.

## 0.3.0

`fomo-agents install --project [flags] [DIR]` places the Factory's workflow package into the project's git-ignored `.fomo/` folder instead of the work user's folders, with the models and read-only limits of `factory.toml` `[agents]`; `check --project` names the pointer settings the project should track and any project skill or agent that shadows one in `.fomo/`. `[agents] package` takes an exact version or a range (`^`, `~`, `>=`, by npm's rules) and `[agents] optional` names extra package skills for project mode; an older `fomo-agents` refuses both keys and has no `--project`. The home-folder mode is unchanged. A fresh machine downloads the binary from the suite's release and checks it against the manifest; the README says how. `install --project --user-settings` also writes the orchestrator model `[agents.<harness>] model` into the work user's own settings (the same three files and keys as the home-folder mode, only the model); without the flag a `note:` names the model and the flag, and the project's tracked settings are never written either way. Project mode needs the pointer settings and, for Claude Code, folder trust; for Claude Code's first start the project's tracked `.claude/settings.json` must carry `env.CLAUDE_CODE_SYNC_PLUGIN_INSTALL` = `"1"`, and `check --project` warns without it (see the README).
Also: the home-folder mode no longer runs `git ls-remote` when `[agents] package` is an exact version already in the cache. Project mode refuses a DIR that is inside a repository but not its top level (exit 2). It keeps the old `.fomo/` (exit 0, a warning) only when the release cannot be got or the swap is refused; any other placing error, such as an `optional` skill the package lacks, exits 3 with `.fomo/` as it was. Its install lock is the empty file `.fomo.lock` beside `.fomo/` in the project's root (not in the cache folder, where lock files would collect), and its git exclude covers `/.fomo` and `/.fomo.*` (the lock file and the swap's folders), each only where no ignore rule does; a project's own `.gitignore` can list `.fomo` and `.fomo.*` instead. `opencode.json` and `opencode.jsonc` are read with `//` and `/* */` comments and trailing commas, as OpenCode reads them, by `check --project` and by the OpenCode plugin (a project agent defined in a commented file is left to the project). `install --project --user-settings` writes the models only after the placing succeeded or a whole `.fomo/` was kept. After each install (either mode) the cache keeps the placed release and the newest others, at most 3 per package repository, and never removes a release used in the last hour; a release is renamed away before it is deleted, so a half-deleted one is never reused; `--ref` clones and other repositories' folders stay.

## 0.2.1

Claude Code read-only agents keep the Skill tool, so they can load their skills: the `tools` line is no longer added.
A default model or PI extension entry set by an earlier install is removed when the config or package no longer sets it, unless the user changed the model since (a note says so).
The package cache is keyed on the repository as well as the ref; the anonymous clone also clears any configured extra auth header.

## 0.2.0

`[agents]` takes `harnesses`, the harnesses the project supports. A harness outside the list is placed with the package defaults: its `[agents.<harness>]` choices are not applied, and `install` prints a note.

## 0.1.0

New tool. `fomo-agents install` places the Factory's workflow package (skills and agents) from a tagged release of the package repository into the work user's own Claude Code, OpenCode and PI folders, renders each agent with the models and tool limits the project's `factory.toml` `[agents]` table chooses, sets each harness's default model in the user's settings, and registers the PI deny-paths extension. `fomo-agents check` warns when a harness does not list a chosen model. It writes nothing in the project; a model a harness does not take is a warning, never a failure.
