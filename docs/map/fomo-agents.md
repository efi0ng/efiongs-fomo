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
* `host set [--package V] [--machine] [--keep]` and `host show` (`host.go`, `internal/agentconf/host.go`): a Factory host is marked by `host.toml` beside `secrets` (`machinedir.HostFiles`: the user's, else the machine-wide one). Without `--machine`, `--keep` writes nothing when the first file found in that lookup holds a valid choice (and says which file), and stops with the path and the parse error when it does not parse, so no per-user file shadows a machine-wide choice and none is written past a broken one. Its range is its own `package`, else `factory-range.toml` on the package repository's `main`; both go through `agentconf.ParseRequirement`, the one resolver, and replace the project's `[agents] package`, which a host does not decode at all (any TOML type). If the host has no range of its own, `run` tests the tree against the range `install` last cached and looks up the current range if it needs to place a tree.
* `check [DIR]`: writes nothing; warns for each pointer setting the project should track and does not, for the old Claude plugin source in `.claude/settings*.json`, and for a project skill or agent named like one in `.fomo/` (`internal/agentproject/check.go`).
* After placing, `install` puts the pinned suite's launcher in the project (`launcher.go`; [fomo](fomo.md)).
* For the `install` reminder about disabled hooks, see [hooks](hooks.md) and `hooksoff.go`.
* OpenCode's read-only agents may run `map-check lookup` by the launcher (`.fomo-bin/fomo` or `fomo.exe`, relative or absolute), besides their read commands.
* `run claude|opencode [-- ARGS]` (`run.go`): places `.fomo/` first only when it is missing, damaged, of an older layout, rendered from other `[agents]` choices or no longer meets `package`, then starts the harness with `.fomo/` loaded and the orchestrator model. `run pi` and `model pi` exit 2 ("needs a harness: claude, opencode").
* `model HARNESS` and `hook NAME` (`account.go`, `internal/accounthooks`): answer a launcher that cannot read TOML. `model` prints the orchestrator model of `[agents.<harness>]`; `hook setup|session_before|session_after` prints the command of `[account.<NAME>]` for this system, and warns on stderr when it is declared for the other system only. Empty when none.
* `fm setup` and `fm claude|opencode [-- hints]` (`fm.go`, `internal/fmplace`): the Floor manager's place, `~/.config/efiongs-fomo/pm/` on every system (no git folder, and `run` still refuses one). `fm setup` makes it, writes its `opencode.json` (the Factory's pointers to `.fomo/` for OpenCode) and its `factory.toml` (the Factory's range from `factory-range.toml`, `optional = ["efiongs-fomo-pm"]`, the orchestrator models from one table in `fm.go` that a test keeps equal to this repository's `factory.toml`) and places `.fomo/` and `.fomo-bin/fomo` at the highest release in the range; `fm` does the same at **each** start (as `install` does, not as `run` does; no network: it starts on the `.fomo/` it has if that tree is whole), then starts the harness with the place as its folder, the manager's skill invoked with the hints (Claude Code `/fomo:efiongs-fomo-pm HINTS`, OpenCode `--prompt`) and `FOMO_IDENTITY` removed from the environment in any case-spelling, so the session's own Linear writes use the place's `.env` (agent-one) while a tab, a pod or a product command it starts reads the product's own (agent-eva). Neither command ever writes `pm.toml`, `page.md`, `notes.md` or `.env`; the `factory.toml` is the Factory's and is rewritten if the range is read and the file differs. A place whose `.env` sets no identity starts with one warning.
* `settings --clone DIR... [--home DIR] [--temp DIR]` (`settings.go`, `internal/harnesssettings`): writes Claude Code's and OpenCode's user settings on the machine for every clone given, the first first: trust, no self-update, one allowed-folder list for both (each clone's parent, the temp folder's `efiongs-fomo`, each product's `[account] folders`). The Factory owns the working list; the native OpenCode array keeps old allows. It also trusts the Floor manager's place in Claude Code (`hasTrustDialogAccepted`) on every run while the folder exists, as it does each clone. It also adds Read and Edit deny rules for the base's `secrets`, `logins`, `ci`, `backup`, `keys` and `state` folders of the Factory's machine folder (Claude Code `permissions.deny`, OpenCode `permission.read` and `permission.edit` for the legacy form), anchored `~/<rel>/**` under the home folder and elsewhere `//abs/**` for Claude Code (a drive `D:/x` is `//d/x`) and the absolute path for OpenCode. A second run with the same inputs changes nothing. The folders follow `--home`. OpenCode's file is under an absolute `XDG_CONFIG_HOME` when set and `--home` is this process's own home (a relative value is ignored); a file with the native ordered `permissions` array gets the Factory's rules appended there (question deny, external_directory allow, read and edit denies), else the legacy `permission` map, where the person's `permission.read` and `permission.edit` keep their order except where a Factory deny replaces the same pattern. New or replaced denies go last (the last match wins in OpenCode); a deny written earlier is not removed when its folder drops out. The home folder or one holding it is refused, no login is written.
* `check-package [DIR]` (`checkpackage.go`, `internal/pkgcheck`): checks a package folder against the format this tool reads and writes nothing. It prints one `error: <file>: <problem>` line for each problem; exit 1 on any, 2 a wrong command line, 3 if it cannot stat `package.json`. `agentpkg.Layout` and `agentrender.Head` serve it.
* Packages: `agentconf` reads the `[agents]` table; `agentpkg` gets the release; `agentproject` builds and swaps the tree; `agentrender` renders each agent file with the harness's model; `agentcheck` asks the harness which models it takes.
* The placed tree: `.fomo/skills` (every harness), `.fomo/agents` with `.claude-plugin` (Claude Code), `.fomo/opencode/` (`agents.json` and a fixed plugin) and `placed.json` (release, commit, hash of every other placed file).

**Where each kind of tooling comes from.**
Two kinds, controlled apart: a product's choice never changes the Factory's tooling. For any project:

* **The Factory's tooling** (this package: `fomo`, its tools, skills and agents) is the highest release in the Factory's range: the host's own `package` if its host file names one, else `factory-range.toml` on the package repository's `main`, read by the same npm rules as a product's `[agents] package` (`agentpkg.Highest`). That file says `package = "^5.0.0"` [off-repo]. A breaking release beyond that range reaches no Factory host using that range until a reviewed pull request there raises it [off-repo]. A host's own `package` that holds it below the highest release in the Factory's range is noted when `install` has a whole tree and when `daemon check` checks the box (`agentpkg.HeldNote`, the same resolver and words). On a Factory host (a host file is there) `install` and `run` do not decode the project's `[agents] package` (`agentconf.ParseForHost`): the TOML must parse, but a value of the wrong type or an invalid requirement does not stop either command. `check` still holds it to the rules.
* **A product's own tooling** (the commands in its `factory.toml` and the scripts the Factory runs from its copy) is never read to choose the Factory's: the daemon's copy follows the tip of the target ([landing daemon](landing-daemon.md), Self-update). A `when = "landing"` release line still makes releases but moves nothing; `[landing] release_tags` is refused by name.

| Host | Factory tooling comes from | Written by |
|---|---|---|
| The CI box (the Droplet) | the daemon user's host file: the range, checked by the daemon before it moves; a failed check leaves it on the old release except for caretaker entry check failures | `ci-box start`, `ci-box set-up` ([ci-box](ci-box.md)) |
| A pod the daemon or its review desk rents | the daemon's own release when known; otherwise the Factory's range ([landing](landing.md), [review](review.md)) | the daemon's pod start, `review answer` |
| Any other review pod (a bare `review run`) | the Factory's range (host file with no `package`) | `internal/podhost` |
| A dev pod's work user; a target account such as `fomo-factory` | the host's existing choice or the Factory's range; a broken release that fails `install` fails the set-up | `dev-pod up`, `dev-pod target setup` ([dev-pod](dev-pod.md)) |
| A developer's own account | no host file: the product's `[agents] package` | nothing |

A host's file lives outside the checkout and the layered settings, so no checkout, project file or `.env` can override it ([factory folders](factory-folders.md)).

## Runs on
The work user on a dev pod, or any machine that wants the package; Linux, macOS and Windows (the `platform` job's Windows leg in `check-jobs.yml`, called by `check.yml`, tests placing and fetching packages, folder renames, the OS file lock, case-insensitive paths, and an install while a launcher runs).

## Used by
[Dev pod and target setup](dev-pod.md) place and use the tool. `dev-pod target setup` and a pod's hook set-up run `hook setup` and `settings`. The Factory's session launcher, on a pod and on a target, runs `model` for OpenCode and runs `hook` and `run` for either harness; a project's own launcher can run `run`.

## Touches
The project's `factory.toml` (`[account]` is a product's hooks and extra folders and is ignored by `install`, `check` and `run`), the package repository and the cache folder (`agents` in the Factory's cache folder, [factory folders](factory-folders.md); with no cache folder, no home, and no `--cache`, it stops and asks for `--cache DIR`). Its project outputs are `.fomo/`, `.fomo.lock`, `.fomo-bin/fomo` and lines in the clone's git exclude file, with staging and backup paths during replacement; never the project's own `.claude`, `.opencode`, `.pi` or tracked settings. `settings` alone writes the user's own `~/.claude.json`, `~/.claude/settings.json` and OpenCode's settings (by default `~/.config/opencode/opencode.json`). `opencode models --standalone` for the model check.

## Gotchas
* The swap (`.fomo.new` to `.fomo/`, the old one to `.fomo.old`) runs under an OS lock on `.fomo.lock`; a swap killed between its renames is put right by the next run.
* A failed fetch or refused swap keeps a whole `.fomo/` that still meets `package` (warning, exit 0 if the remaining steps succeed); otherwise exit 3. A host requirement no release meets fails without falling back. `.fomo/` is never left partial.
* `run` never swaps in a newer release merely because one is available: that is `install`'s job, so a new release alone does not replace the tree under running sessions.
* A leftover `[agents.pi]` and any `pi` entries in `agents.harnesses` are ignored, with one `warning:` line for each of those two settings present (`Config.Warnings`, printed by install, check, run and model); the run goes on.
* `ReadLayout` takes the package's list from the `fomo` key (`{"skills","agents"}`), reading the `pi` key only if `fomo` is absent, for older manifests. A present `fomo` key (null included) is the layout; missing skills or agents is an error, with no fall-through. `[agents.pi]`'s contents are not validated, and repeated `pi` in `harnesses` warns once.
* A review pod is a Factory host: a `cmd/fomo-agents` test that would read the host file sets its own list, else it fails there.
* The model check only warns; a model the harness does not take falls back to the harness's default [off-repo]. Claude Code cannot list models, so its models are checked against its aliases and the `claude-...` form.
* For OpenCode 2's `models`, the model check waited and failed without `--standalone` [off-repo].
* Only OpenCode's read-only agents get a bash allowlist; Claude Code gets its limits from the package's own agent text.
* The launcher lives in `.fomo-bin/`, never inside `.fomo/`: on Windows a folder holding a running program cannot be renamed, and the swap renames `.fomo/`. A running launcher is renamed aside (`fomo.exe.old-<pid>`), and a later launcher replacement removes the leftover if it can.
* This repository is a project of its own: its `factory.toml` has an `[agents]` table and a `[hooks]` table, so with hooks on a new branch worktree can get its own `.fomo/` and launcher ([hooks](hooks.md)). See [factory folders](factory-folders.md) for its tracked deny rules. Its clone needs `.fomo-bin/fomo` before the Monitor can update its package: for a listed project with `[agents]`, the missing launcher is reported as "the Factory's package was not placed", and the other updates go on.
* A package whose pin has no `fomo` is installed with a note and leaves any existing launcher as it is; a launcher download whose sha256 is not the pin's fails the install (exit 3) after `.fomo/` is placed.
* On a tree with no `.git` (a trial's tar) `install` has no git top level to find: name the folder, `install DIR`; with none given it refuses.
* The Floor manager's place is no git folder and `run` still refuses one, so a tab opened with no product folder never becomes a session with the place's identity; the place's `fm` is the only start there.
* Exit codes: 0 done (with warnings), 2 a wrong command line, 3 a bad `factory.toml`, a requirement no release meets, a write failure or a harness that cannot start; `run` otherwise returns the harness's status.

## Avoid
* Editing or tracking anything under the placed `.fomo/`, or keeping a copy of the package, its launcher or its tools pin in the project: `install` can replace `.fomo/`; a change goes to the package and `install` places it again.
* `install` writing the work user's harness settings or the project's tracked settings (only `settings` writes the harnesses' user settings, never a login): the pointer settings are the project's, and `check` only names them.
* Placing a branch, `main` or a partial version: only a `vX.Y.Z` release is placed.

## Removed
`efiongs-fomo-pm` in a product's `[agents] optional` (this repository's `factory.toml` no longer lists it): the Floor manager's skill is placed by `fm` into its place, and a product that still lists it places a copy that `fm` does not start from.

The project's `[agents] package` as the pin of the daemon, a pod the daemon rents or a Factory account's tooling: the host file's range replaces it there. The PI harness: `run pi`, `model pi`, the placed `.fomo/pi/` and the model check's `pi --list-models` are gone, and `[agents.pi]` is accepted but ignored (a placed `.fomo/` of an older layout is placed again). `check-package` no longer requires a PI extension or `inheritSkills`. The home-folder mode (earlier releases) and `--user-settings`: only project mode is left. The package cache `fomo-agents` in the user's cache folder: it is now `agents` in the Factory's cache folder, fetched again once; the old one is left in place.

## Quality
* **Invariants:**
  * Package checking and placement must share one definition of the package format.
* **Evidence a change needs:** a fake-file probe per harness when a deny rule changes; the harnesses refuse to read a `*.env` path [off-repo], so probe with another file name.
