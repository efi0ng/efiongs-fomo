---
paths:
  - cmd/fomo-agents
  - internal/accounthooks
  - internal/agentcheck
  - internal/agentconf
  - internal/agentpkg
  - internal/agentproject
  - internal/harnesssettings
  - internal/fmplace
  - internal/agentrender
  - internal/pkgcheck
  - internal/podhost
---
# fomo-agents

## What it is
Places the workflow package (skills and agents, `agentpkg.DefaultRepo`) into a project's own `.fomo/` folder for Claude Code and OpenCode, with the models the project's `factory.toml` chooses, and starts a harness session on it. Project mode only; `--project` is accepted and ignored, and an unknown flag such as `--ref` is exit 2. Full flags and `factory.toml` keys: `cmd/fomo-agents/README.md`.

* `install [DIR]` (`project.go`): picks the highest release meeting `[agents] package` (on a Factory host, the host's range instead: `host.go`; below), clones it, places it, then runs the model check.
* `host set [--package V] [--machine] [--keep]` and `host show` (`host.go`, `internal/agentconf/host.go`): a Factory host is marked by `host.toml` beside `secrets` (`machinedir.HostFiles`: the user's, else the machine-wide one). `--keep` writes nothing when any file of that lookup already holds a valid choice (and says which file), and stops with the path and the parse error when one does not parse, so no per-user file shadows a machine-wide choice and none is written past a broken one. Its range is its own `package`, else `factory-range.toml` on the package repository's `main`; both go through `agentconf.ParseRequirement`, the one resolver, and replace the project's `[agents] package`, which a host does not decode at all (any TOML type); a blank `package` is no choice of the host's own. `run` uses the range `install` last cached and looks nothing up.
* `check [DIR]`: writes nothing; warns for each pointer setting the project should track and does not, for the old Claude plugin source in `.claude/settings*.json`, and for a project skill or agent named like one in `.fomo/` (`internal/agentproject/check.go`).
* After placing, `install` puts the pinned suite's `fomo` for the machine at `.fomo-bin/fomo` (`fomo.exe` on Windows), checked against the pin's sha256 (`launcher.go`; [fomo](fomo.md)). `GIT_DIR`, `GIT_INDEX_FILE` and `GIT_WORK_TREE` are cleared at start, so a run from a git hook acts on the project it names.
* `install` turns no git hooks on. When `factory.toml` has a `[hooks]` table and the clone's hooks are off, it prints one `hooks:` line with the command (`hooksoff.go`; [hooks](hooks.md)).
* OpenCode's read-only agents may run `map-check lookup` by the launcher (`.fomo-bin/fomo` or `fomo.exe`, relative or absolute), besides their read commands.
* `run claude|opencode [-- ARGS]` (`run.go`): places `.fomo/` first only when it is missing, damaged, of an older layout, rendered from other `[agents]` choices or no longer meets `package`, then starts the harness with `.fomo/` loaded and the orchestrator model. `run pi` and `model pi` exit 2 ("needs a harness: claude, opencode").
* `model HARNESS` and `hook NAME` (`account.go`, `internal/accounthooks`): answer a launcher that cannot read TOML. `model` prints the orchestrator model of `[agents.<harness>]`; `hook setup|session_before|session_after` prints the command of `[account.<NAME>]` for this system, and warns on stderr when it is declared for the other system only. Empty when none.
* `fm setup` and `fm claude|opencode [-- hints]` (`fm.go`, `internal/fmplace`): the Floor manager's place, `~/.config/efiongs-fomo/pm/` on every system (no git folder, and `run` still refuses one). `fm setup` makes it, writes its `opencode.json` (the Factory's pointers to `.fomo/` for OpenCode) and its `factory.toml` (the Factory's range from `factory-range.toml`, `optional = ["efiongs-fomo-pm"]`, the orchestrator models from one table in `fm.go` that a test keeps equal to this repository's `factory.toml`) and places `.fomo/` and `.fomo-bin/fomo` at the highest release in the range; `fm` does the same at **each** start (as `install` does, not as `run` does; no network: it starts on the `.fomo/` it has), then starts the harness with the place as its folder, the manager's skill invoked with the hints (Claude Code `/fomo:efiongs-fomo-pm HINTS`, OpenCode `--prompt`) and `FOMO_IDENTITY` removed from the environment in any case-spelling, so the session's own Linear writes use the place's `.env` (agent-one) while a tab, a pod or a product command it starts reads the product's own (agent-eva). Neither command ever writes `pm.toml`, `page.md`, `notes.md` or `.env`; the `factory.toml` is the Factory's and is rewritten on every run. A place whose `.env` sets no identity starts with one warning.
* `settings --clone DIR... [--home DIR] [--temp DIR]` (`settings.go`, `internal/harnesssettings`): writes Claude Code's and OpenCode's user settings on the machine for every clone given, the first first: trust, no self-update, one allowed-folder list for both (each clone's parent, the temp folder's `efiongs-fomo`, each product's `[account] folders`). The Factory owns that whole list; every other key stays. It also trusts the Floor manager's place (`hasTrustDialogAccepted`) on every run while the folder exists, as it does each clone. It also adds Read and Edit deny rules for the base's `secrets`, `logins`, `ci`, `backup`, `keys` and `state` folders of the Factory's machine folder (Claude Code `permissions.deny`, OpenCode `permission.read` and `permission.edit`), anchored `~/<rel>/**` under the home folder and elsewhere `//abs/**` for Claude Code (a drive `D:/x` is `//d/x`) and the absolute path for OpenCode; the rules are additive, a second run changes nothing, and a user's own rule or a stale Factory entry is never removed. The folders follow `--home`. OpenCode's file is under an absolute `XDG_CONFIG_HOME` when set and `--home` is this process's own home (a relative value is ignored); a file with the native ordered `permissions` array gets the Factory's rules appended there (question deny, external_directory allow, read and edit denies), else the legacy `permission` map, where the person's `permission.read` and `permission.edit` keep their order and the Factory's denies come last (the last match wins in OpenCode); a rule written earlier is not removed when its folder drops out. The home folder or one holding it is refused, no login is written.
* `check-package [DIR]` (`checkpackage.go`, `internal/pkgcheck`): checks a package folder against the format this tool reads and writes nothing. It prints one `error: <file>: <problem>` line for each problem; exit 1 on any, 2 a wrong command line, 3 no `package.json`. `agentpkg.Layout` (with `Extensions`) and `agentrender.Head` serve it.
* Packages: `agentconf` reads the `[agents]` table (other tables ignored, an unknown key inside it refused); `agentpkg` lists release tags and clones one shallow and anonymous into the cache; `agentproject` builds and swaps the tree; `agentrender` renders each agent file with the harness's model; `agentcheck` asks the harness which models it takes.
* The placed tree: `.fomo/skills` (every harness), `.fomo/agents` with `.claude-plugin` (Claude Code), `.fomo/opencode/` (`agents.json` and a fixed plugin) and `placed.json` (release, commit, hash of every file).

**Where each kind of tooling comes from.**
Two kinds, controlled apart: a product's choice never changes the Factory's tooling. For any project:

* **The Factory's tooling** (this package: `fomo`, its tools, skills and agents) is the highest release in the Factory's range: the host's own `package` if its host file names one, else `factory-range.toml` (`package = "^5.0.0"`) on the package repository's `main`, read by the same npm rules as a product's `[agents] package` (`agentpkg.Highest`). A breaking release reaches no Factory host until a reviewed pull request there raises the range. A host held below the highest release in the range says so at each `install`, and `daemon check` says it for the box (`agentpkg.HeldNote`, the same resolver and words). On a Factory host (a host file is there) `install` and `run` do not read the project's `[agents] package` at all (`agentconf.ParseForHost`), so a malformed value there stops nothing of the Factory's; `check` still holds it to the rules.
* **A product's own tooling** (the commands in its `factory.toml` and the scripts the Factory runs from its copy) is never read to choose the Factory's: the daemon's copy follows the tip of the target ([landing daemon](landing-daemon.md), Self-update). A `when = "landing"` release line still makes releases but moves nothing; `[landing] release_tags` is refused by name.

| Host | Factory tooling comes from | Written by |
|---|---|---|
| The CI box (the Droplet) | the daemon user's host file: the range, checked by the daemon before it moves; it stays on its old release if the new one fails the check | `ci-box start`, `ci-box set-up` ([ci-box](ci-box.md)) |
| A pod the daemon or its review desk rents | the daemon's own release, in the machine-wide host file, as root, before any product script | the daemon's pod start, `review answer` ([landing](landing.md), [review](review.md)) |
| Any other pod (a bare `review run`) | the Factory's range (host file with no `package`) | `internal/podhost` |
| A dev pod's work user; a target account such as `fomo-factory` | the Factory's range; a broken release in it fails the set-up until withdrawn or fixed | `dev-pod up`, `dev-pod target setup` ([dev-pod](dev-pod.md)) |
| A developer's own account | no host file: the product's `[agents] package` | nothing |

A host's file is its user's own and outside the layered settings, so no checkout, project file or `.env` can change it ([factory folders](factory-folders.md)). The first release on a new host comes by the product's range (it admits the newest release); the set-up then writes the file.

## Runs on
The work user on a dev pod, or any machine that wants the package; Linux, macOS and Windows (the `platform` job's Windows leg of `check.yml` tests the placing and fetching packages, which rename folders, hold an OS file lock and compare paths without case, and an install while a launcher runs).

## Used by
`dev-pod up` downloads it from its own suite's release, marks the work user a Factory host (`host set --keep`) on every pod, and runs `install` in each repository whose `factory.toml` has an `[agents]` table ([dev-pod](dev-pod.md)). `dev-pod target setup` and a pod's hook set-up run `hook setup` and `settings` ([dev-pod](dev-pod.md)). The Factory's session launcher, on a pod and on a target, runs `model`, `hook` and `run`; a project's own launcher runs `run`.

## Touches
The project's `factory.toml` (`[account]` is a product's hooks and extra folders and is ignored by `install`, `check` and `run`), the package repository and the cache folder (`agents` in the Factory's cache folder, [factory folders](factory-folders.md); with no cache folder, no home, and no `--cache`, it stops and asks for `--cache DIR`). In the project it writes only `.fomo/`, `.fomo.lock`, `.fomo-bin/fomo` and lines in the clone's git exclude file; never the project's own `.claude`, `.opencode`, `.pi` or tracked settings; `settings` alone writes the user's own `~/.claude.json`, `~/.claude/settings.json` and `~/.config/opencode/opencode.json`. `opencode models` for the model check.

## Gotchas
* The swap (`.fomo.new` to `.fomo/`, the old one to `.fomo.old`) runs under an OS lock on `.fomo.lock`; a swap killed between its renames is put right by the next run.
* A failed fetch or swap keeps a whole `.fomo/` that still meets `package` (warning, exit 0); otherwise exit 3, and `.fomo/` is never left partial.
* `run` never swaps in a newer release: that is `install`'s job, so sessions already running in the checkout keep their tree.
* A leftover `[agents.pi]` or `pi` in `agents.harnesses` is one `warning:` line (`Config.Warnings`, printed by install, check, run and model) and is ignored; the run goes on.
* `ReadLayout` takes the package's list from the `fomo` key (`{"skills","agents"}`), else from the `pi` key, which is a manifest name kept so every released package still installs; a `fomo` key with no skills or agents is an error, with no fall-through; a present `fomo` key (null included) is the layout, and `pi` is read only when `fomo` is absent. `[agents.pi]`'s contents are not validated, and repeated `pi` in `harnesses` warns once.
* A review pod is a Factory host: a `cmd/fomo-agents` test that would read the host file sets its own list, else it fails there.
* The model check only warns; a model the harness does not take falls back to the harness's default. Claude Code cannot list models, so its models are checked against its aliases and the `claude-...` form.
* OpenCode 2's `models` starts a managed service on one machine-wide port unless run with `--standalone`; the model check waited and failed without it.
* Only OpenCode's read-only agents get a bash allowlist; Claude Code gets its limits from the package's own agent text.
* The launcher lives in `.fomo-bin/`, never inside `.fomo/`: on Windows a folder holding a running program cannot be renamed, and the swap renames `.fomo/`. A running launcher is renamed aside (`fomo.exe.old-<pid>`), and a later install removes the leftover once it has ended.
* This repository is a project of its own: its `factory.toml` has an `[agents]` table and a `[hooks]` table, so a new worktree of it gets its own `.fomo/` and launcher, and its tracked `.claude/settings.json` and `opencode.json` deny the folders `settings` denies (the list is kept by hand, [factory folders](factory-folders.md)). Its clone needs `.fomo-bin/fomo` before the Monitor updates it: once the clone's `main` holds `[agents]`, an update of a clone without the launcher stops at "the Factory's package was not placed".
* A package whose pin has no `fomo` is installed with a note and no launcher; a launcher download whose sha256 is not the pin's fails the install (exit 3) after `.fomo/` is placed.
* On a tree with no `.git` (a trial's tar) `install` has no git top level to find: name the folder, `install DIR`; with none given it refuses.
* The Floor manager's place is no git folder and `run` still refuses one, so a tab opened with no product folder never becomes a session with the place's identity; the place's `fm` is the only start there.
* Exit codes: 0 done (with warnings), 2 a wrong command line, 3 a bad `factory.toml`, a requirement no release meets, a write failure or a harness that cannot start; `run` otherwise returns the harness's status.

## Avoid
* Editing or tracking anything under the placed `.fomo/`, or keeping a copy of the package, its launcher or its tools pin in the project: the next `install` replaces `.fomo/`; a change goes to the package and `install` places it again.
* `install` writing to the work user's home folders or the project's tracked settings (only `settings` writes there: the harnesses' user settings, never a login): the pointer settings are the project's, and `check` only names them.
* Placing a branch, `main` or a partial version: only a `vX.Y.Z` release is placed.

## Removed
`efiongs-fomo-pm` in a product's `[agents] optional` (this repository's `factory.toml` no longer lists it): the Floor manager's skill is placed by `fm` into its place, and a product that still lists it places a copy no one starts from.

The project's `[agents] package` as the pin of the daemon, a pod the daemon rents or a Factory account's tooling: the host file's range replaces it there. The PI harness: `run pi`, `model pi`, `[agents.pi]`, the placed `.fomo/pi/` and the model check's `pi --list-models` are gone (a placed `.fomo/` of an older layout is placed again), and `check-package` no longer requires a PI extension or `inheritSkills`. The home-folder mode (earlier releases) and `--user-settings`: only project mode is left. The package cache `fomo-agents` in the user's cache folder: it is now `agents` in the Factory's cache folder, fetched again once; the old one is left in place.

## Quality
* **Invariants:**
  * `check-package` holds the package format `fomo-agents` reads: header YAML subset, `package.json` lists, agent keys, bundled paths; one definition (FOMO-110).
* **Evidence a change needs:** a fake-file probe per harness when a deny rule changes; the harnesses refuse to read a `*.env` path, so probe with another file name.
