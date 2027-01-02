# dev-pod changelog

## 2.9.2

A finished dev pod is no longer kept by the git repositories its project's Python tests made: the look at unpushed work, which the idle guard, `drop` and `list` share, skips pytest's own temp folders (`pytest-of-<user>`) as it skips `node_modules`. A repository anywhere else under the work user's home, a temp folder included, still holds the pod. A pod already running keeps its old guard; `drop` and `list` skip the folders on it too.

## 2.9.1

- `dev-pod up` and `dev-pod target session` start their session, and the ssh line `up` prints works as pasted, when the path of the known-hosts file has a space (on a Mac it is under `Application Support`). Before, ssh refused with "Host key verification failed".

## 2.9.0

- Every broker sign-in is with a key. A credentials file that holds only a password is refused, saying to run `ci-box computer set-up` on a computer.
- A computer signs in to its pods with its own `computer_ssh_key` beside the named key file.

## 2.8.0

- A broker credentials file may hold a key in place of a password.

## 2.7.1

- Built with the module's new requirements (age and terminal input, for `ci-box computer`); nothing in what it does changes.

## 2.7.0

- Signs in to the broker and the pods with this computer's own keys where it has them, else with the shared logins and key.

## 2.6.5

Built with the pool's new `registry_id` of a repository's `image`. Nothing changes in what this tool does.

## 2.6.4

* Built with the pool's new per-repository CPU pod size; nothing it does changes.

## 2.6.3

No change in what `dev-pod` does: the code it shares with `review` to remove keys from text also removes them from the names of a review record's files.

## 2.6.2

dev-pod no longer refuses a pod when a secret or settings file saved with a byte-order mark lacks its first key only because of that mark.

## 2.6.1

The target check is also offered to `ci-box dev-pod-settings`; `dev-pod` behaves as before.

## 2.6.0

No change in behaviour: the GitHub package this tool is built with gained calls the landing daemon uses.

Also reads `settings.<identity>.env` from the Factory's secrets folder, after `secrets.<identity>.env` and winning over it; nothing needs to move; an App whose client id is not the one the identity's own files name is refused; a clone, and so `up` for a project with no set-up of its own, now stops on any fault in the App's settings and is anonymous only when a setting is missing; on Windows, a name in the checkout's `.env` and two spellings of a name in one file now match in any case; a repository asked for by the name it had before a move or rename is now refused.

## 2.5.2

No change in what it does: the shared GitHub package gained a read of workflow runs for `plan runs`.

## 2.5.1

A relative `SETTINGS_FILE` or `SECRETS_FILES` path written in a checkout's `.env` is now read from that checkout's folder, not from the folder the command runs in. Absolute paths and paths set in the environment are as before.

## 2.5.0

`up` and `target setup` turn the Factory's git hooks on (`hooks on`, by the clone's own launcher) in each clone whose `factory.toml` has a `[hooks]` table, after every project's set-up. A refusal removes the pod, or fails that product of the account.

## 2.4.0

* The pin file also holds Go, cistore and needs-you, marked `image`: only the pod image (`images/pod`) installs them. An account's set-up installs the same tools as before.
* `up` names the first clone's repository to the pool and warns when the pod has the pool's default image.
* `up --harness claude` now refuses a pod without Claude Code at the set-up stage and removes it: run `install-claude-code` in the project's set-up or image, or give `--latest` where the project's update installs it.
* `up` brings the session's harness on the pod to the version this release pins, an older one too, before the workflow package and the harness settings. A download that has not started in 30 seconds or finished in 3 minutes is given up, and `up` warns and keeps the pod's version; so does a new version whose `--version` fails. A pod without the harness gets none, and `--latest` skips it.

## 2.3.5

The usage text of `up` names the three values `--asked-by` takes: `session|daemon|schedule`.

## 2.3.4

Rebuilt with the shared broker-config code; no change in behaviour.

## 2.3.3

No change in what it does: the package it reads broker logins with now also makes a product box's.

## 2.3.2

The pinned account installs are Claude Code 2.1.358 and OpenCode 2.6.7 (were 2.1.337 and 2.4.5).

## 2.3.1

`dev-pod target new-account` puts the new account's key in `keys\<user>` in the Factory's machine folder, which the deny rules cover, in place of `accounts\<user>\ssh_key`; the entry it prints names it as before. An account made earlier keeps working: its `key_file` names the old place. Move its `ssh_key` and `ssh_key.pub` to `keys\<user>` and `keys\<user>.pub` and change `key_file` to keep it under the deny rules.

## 2.3.0

No change in what it does: it imports packages that gained the Factory host file's place and reader (`machinedir.HostFiles`, `agentconf.ReadHost`).

`up` makes the work user a Factory host before it places the package, and `target setup` makes the account one with the account's own `fomo-agents host set --keep`: the package is the Factory's range there, whatever a project says. `--keep` leaves a choice already made, also a machine-wide one, and a host file that does not parse stops it. Nothing is written in the account of the person who runs either. The host file is written on every dev pod, also one whose repositories have no `[agents]` table and no setup hook.

## 2.2.0

`target setup` also places `cistore` in the account's `tools/bin` (`cistore.exe` on Windows), from the same suite release as `fomo-agents`, `needs-you` and `model-use` and checked against its manifest (or from a `--pod-tools DIR` that holds it). A session's `progress append` sends its note through `cistore` on the path, so before this a note written in an account waited in the spool. Run `target setup` again on each account after installing. Needs a suite release that carries `cistore`.

## 2.1.0

`target setup` and `target session` take a product the target's `products` does not list: its clone is `<folder>/<repo>` (`<folder>\<repo>` on Windows), with no change to the machine file. A listed product keeps its folder.

## 2.0.2

`dev-pod up` also waits while Herdr's window answers "This machine's layout is unavailable", so a new pod's session shows in the window instead of running unseen.

## 2.0.1

The shared identity check moved into the secrets package; no change in behaviour.

## 2.0.0

No change in what it does. It is built with the new `fomo-agents` internals, which no longer know PI (`factory.toml` lookup and the placed-tree record are unchanged).

`dev-pod` no longer brings up or logs in PI. `--harness pi` is refused, naming `claude` and `opencode`; a `[commands.update.pi]` table in the project file gives one `warning:` line and is ignored. Every pod and target keeps its ChatGPT login through OpenCode's store: the feed record and the second push say `opencode` (also for Claude Code sessions), and `dev-pod target session` asks `pod-login has opencode`. The session launchers (`fomo-session`, `fomo-session.ps1`) lose their PI branch. Install the new `pod-login` and `dev-pod` together (a pod gets the matching `pod-login` from the same release).

A first OpenCode push that the receiver answers with `opencode: no database yet` (it wrote nothing) is a failed delivery: the session does not start and the pod is kept. A Claude Code pod kept after its session failed to start still gets OpenCode's login store prepared for the Monitor's renewals. `[commands.update.pi]` written as a table is also a warning, not a load error.

## 1.5.0

The default folders are the Factory's own, under one machine folder (`efiongs-fomo` in the local app data folder on Windows, in the user config folder elsewhere); an older folder is used while it exists and the new one does not. Downloaded programs start afresh in the Factory's cache folder. `AFT_CACHE` and every path setting still win.

A target with no `key_file` and a machine file with no `ssh_key_file` logs in with `keys/<target>` in the Factory's machine folder; a target's own key, then the machine's, still come first.

## 1.4.4

Starts its programs through the Factory's command starter, so a program started by one with no console window opens none. Nothing else changes.

## 1.4.3

The suite's shared dependency list changed (the Monitor's window libraries were added), which gives every tool a new version number. What this tool does has not changed.

## 1.4.2

No change in what it does: it shares the job service and schedule packages, whose start now carries optional arguments.

## 1.4.1

The download of a tool from the suite's release, and the `--pod-tools` folder read, moved to a package that `review` shares. Nothing changes in what `up` or `target` do.

## 1.4.0

Rebuilt with `internal/jobtoken`, which gained the direct send of a message with a token file and the token's claims; `dev-pod` itself is unchanged.

`dev-pod target setup` also installs `model-use` (from the release or `--pod-tools`). The target launcher takes `--report` (`-Report` on Windows): with a progress token file it starts `model-use report` before `session_before`, closes its input after `session_after`, waits at most 60 seconds for the last report, and deletes the token file; a killed launcher leaves the reporter to send it, except on a Windows target when the ssh connection ends (closed tab, dropped ssh): Windows ends the reporter too and no last report is sent. `model-use` missing or failing to start is one line and the session goes on. A pod's launcher never reports.

`dev-pod target session` prepares the session itself, each refusal before the tab opens: a harness with no login on the target is refused by name (run `target login`); a plan's worktree is the one git lists in the product's clone for `wip/<plan>` (a listed one whose folder is gone is refused, naming `git worktree prune`), else the clone's own `fomo plan new` makes it (refusals in its words); the workflow package is placed where `.fomo` is missing; and a progress token of the settings' `[report] kind` is put under `<folder>/tokens` (mode 600 on Linux, the user alone on Windows) and the launcher reports the session's model use with it. Each launch that makes a token also deletes the `factory-*.json` files in that folder older than 12 hours (a launcher killed before it deleted its own), best effort. No token made is one line, and the session starts. A quick fix makes no worktree. `--cwd` and `--progress-token` stay: with `--progress-token` the caller does its own reporting, and no login is checked. A product hook that starts its own reporter must stop doing so before the command is used without `--progress-token`.

## 1.3.0

`clone_from = { "repo" = "owner/name" }` in a `[[targets]]` entry and in the project's file names where a missing clone comes from. A target's products have one fixed order, by name. `[commands] setup` is optional: left out, `up` runs no set-up command. The product's `[account]` table also takes `folders`.
The parts of a target's set-up: the pinned tools (Node, Claude Code, OpenCode, rg, fd, jq, gitleaks, from one pin file with the sha256 of each download, checked before anything is uploaded) installed under `<folder>/tools`, the Factory's `fomo-agents` and `needs-you` placed beside them, the clone of a product's repository (an existing clone is moved forward only on its default branch with no local change), and the account's git sign-in. A target's launcher puts `<folder>/tools/bin`, `tools/npm` and `tools/node24` first on the path, before every `path_first` folder. A Windows script too long for one command line is sent to the target as a file first.
`dev-pod target setup --target T [--product repo[:root]]...` sets an account up in one command: the check of the account (PowerShell 7 and git; an install due while a Claude Code or OpenCode session of the account runs is refused), the installs, the clones, the Factory's package in each clone that asks for it, the git sign-in, the logins (a refused ChatGPT login or a missing Claude token is named at the end, the rest goes on), the harness settings for every product of the entry, then each product's `setup` hook (a process of its own with `FOMO_PLACE=target`, stopped with all it started after 2 hours). It prints one line for each change and the number of changes, or "nothing changed". A clone or hook that fails stops that product only: the end names it, exit 3.
A pod whose project file has no `[commands] setup` is cloned (in full, from `clone_from` or the caller's own origin, the first clone with a read-only token sent as input), given the workflow package (a package that cannot be placed fails the set-up), the git sign-in and the harness settings, and each clone's `setup` hook runs with `FOMO_PLACE=pod`, all within `setup_seconds`; a failure removes the pod. `up` refuses before renting a clone with no known address and a clone directly in the work user's home folder. A project with `[commands] setup` runs as before, with one note when a clone declares a Linux `setup` hook.
`dev-pod target new-account --user U --folder F [--exclude-defender] [--dry-run]` makes the local account an agent session runs in on a Windows machine, from the administrator script the program carries (nothing to fetch; paste one line in an administrator prompt). A rerun changes only what is missing: a standard user with a random password that is never shown, hidden from the sign-in screen, the caller's own ssh key, the work folder's rights, the optional Defender exclusion, then an ssh login as the account. It changes no rights on a folder or file it did not make and removes nothing. `--dry-run` needs no administrator and changes nothing (a host key it cannot read is skipped with one line, and the entry is printed by a real run). It ends by printing the `[[targets]]` entry for the machine file, host key included. On another system it names the README's steps for a Linux account and changes nothing.

## 1.2.7

A machine file's `[files]` names are added to the project file's; a name in both is still refused. Before, the machine file's table replaced the project's whole.

## 1.2.6

No change in what it does: the caller's SSH key is now written by the shared private-file writer (`internal/privatefile`): staged with its final rights, then renamed, and never over a key that appeared since it was read.

## 1.2.5

* A leased pod refused as busy is reported with its whole reading: host CPUs, load, free CPUs, workers and slowdown.

## 1.2.4

* A leased pod dropped at its ready limit is named with the last read that failed on its own, not with the read the limit cut off (`i/o timeout`).

## 1.2.3

Built with the SSH test server as extended for the landing tool's tests (a test helper); nothing changes in this tool.

## 1.2.2

Built with the pool's start-script package as changed to reap dead processes on the pod; the pool, not this tool, starts pods with it, so nothing changes in this tool.

## 1.2.1

The pool's answers may carry the new optional fields `card`, `running_since` and `provider` (landing leases); this tool sends no landing request and behaves as before. A pool request that finds no allowed card on offer now answers `no pod` naming no provider.

## 1.2.0

A machine file (`--machine`, default `<user config folder>/efiongs-fomo/dev-pod.toml`) holds the machine's keys, pool login and report broker, so a project file may leave them out; the project file is found through `factory.toml`'s `[dev_pod] config` when `--config` is not given. `[[secret_files]]` takes `path` (with `keys`, `rename`, `set`, `optional`) in place of `env`, several sources merging into one pod file, and `[never_send]` refuses a listed file or a sent value equal to a listed key before a pod is rented. `up --idle-minutes N` overrides `idle_minutes` for that pod. Without a report broker, `[needs_you]` and `[progress]` are skipped with one line instead of refused. The caller key `up` makes is readable by its user alone on Windows too. A project file of the earlier form works unchanged.

With `[model_login]` in the machine file (plus `feed_dir` and `known_hosts_file`), `up` delivers the model logins: it asks the Monitor for the ChatGPT login over the broker and chooses the route before renting (the subscription when one tiny OpenAI answer completes, the paid key only for a PI or OpenCode pod when the subscription is unavailable and the Monitor's switch is on, a refusal naming OpenAI's code and message otherwise), reads Claude's token from a local JSON file the machine file names and puts it on the pod as the project's `[session] model_file`, places `pod-login`, pushes the session's own login, pins the pod's host key in `known_hosts_file` and writes the feed record the Monitor's renewals read (`drop` removes it). A failed push keeps the pod, starts no session and exits 3 with the ssh and drop lines. The idle guard counts `pod-login` as no work. Nothing changes without `[model_login]`, except that the guard's ignore lists name `pod-login`.

New option `up --pod-tools DIR` (and `target login --pod-tools DIR`): the pod tools (`pod-login`, `fomo-agents`, `model-use`; for a target `pod-login`, `pod-login.exe` on Windows) are placed from `DIR/<tool>` when that file exists, each with one note naming its sha256, and from the release otherwise; a folder that is missing or holds none of them is refused before anything is rented (exit 2). For testing a build before its release.

`up` starts the pod's agent session with the Factory's own launcher, from the project's file alone. With a `[session]` table (`note`, and the `model_file` of the model logins), `up --plan P` starts a session that orchestrates the plan P, and `up --quick-fix ABC-123 --words "..."` one that makes that issue's quick fix with the owner's words; a plan that is no slug, a key not of the form `ABC-123` and a quick fix without words are refused before a pod is rented (exit 2). `--no-session` starts none. The first prompt is the Factory's, then the project's `note`, and goes on the pod as a command's input (`~/.fomo/session-prompt.txt`), never in a command line. The launcher, `/usr/local/bin/fomo-session`, starts in the clone whose `factory.toml` has `[dev_pod] config` naming the project's file, writes the harness's name to `~/.fomo/session-harness`, starts the harness through `fomo-agents run` with the model file's values in its environment only, and runs the product's hooks from that `factory.toml` (`[account.session_before]` before the harness, `[account.session_after]` once after it, also on a HUP, INT or TERM; each its own process with `FOMO_PLACE=pod`; a failing hook warns). It runs in Herdr where `hc` is on the path (a machine for the pod, a space and tab named for the plan), else in tmux over the tool's own ssh, with the host key `up` pinned. `up` and `list` make Herdr forget the machines of dev pods that are gone; `drop` forgets its own. `drop --json` prints `{"name", "dropped", "refused": "unpushed"|"look_failed"|"no_answer"|null, "lines"}` and still exits 1 on a refusal. `up` prints a start line and, with the pod's price, the time to ready; `--json` gains `ready_s` and `session`. A project file that still sets `[session] command` has that command started as `command HARNESS` (its first prompt at `prompt_file`) in place of the launcher. A file with no `[session]` table starts no session, as before. Needs the suite's `fomo-agents` with `model` and `hook` on the pod (the one `up` places).

Trial fixes for `target`: the SSH client asks for the pinned host key's algorithm (a Windows OpenSSH service holds an ECDSA, an RSA and an ed25519 key and was refused as "changed"); a port-22 target is pinned in `known_hosts_file` by its bare name, as OpenSSH looks it up (`[host]:22` is never matched); a second upload to a Windows target replaces the file instead of failing on `Set-Acl` (SeSecurityPrivilege), and an upload that prints no longer panics.

Flags after a positional name now parse (`dev-pod drop NAME --json` was refused as "one pod name is needed"); the usage text and the README list every flag of `up` (`--quick-fix`, `--words`, `--no-session`), `drop` (`--json`) and `target login` (`--pod-tools`), kept in step by a test.

Shipping fixes: an env-var secret source is held to the never-send list line by line; `set` values escape backslashes; a project file holding every machine key skips the default machine file with one note (`--machine` still refuses a key in both); `up`/`list` keep a record under 10 minutes old; the known-hosts file is written under a lock file and by rename; `up --json` names a kept pod on stdout with an `error` field; a claude pod with `[model_login]` and no token or `model_file` is refused before renting; the default product is named by the origin remote; the Herdr command line builds on Linux and macOS.

New `dev-pod target login` and `dev-pod target session` for an ssh machine that is no pool pod (a `[[targets]]` entry of the machine file: name, address, port, user, key, host key, `os` `linux` or `windows`, the folder its files go to, each product's clone, and its own `[[targets.secret_files]]`, which no pool pod ever reads). `login --harness H` delivers what `up` does (the project's secret files, the target's own, the model file readable by the target's user alone, `pod-login` for the target's system, the ChatGPT login and a feed record marked `"local": true` so the Monitor renews it); the paid-key route is refused, and a target whose host key differs from the machine file's pin is refused before anything is sent. `session --plan P | --quick-fix KEY --words W [--product repo[:root]]... [--cwd PATH] [--progress-token FILE]` places the Factory's launcher (`fomo-session` in sh, `fomo-session.ps1` for PowerShell 7 on Windows) and the first prompt and opens it in Herdr. A product is `repo[:root]`; only the root `.` is taken for now, and any other root is refused before anything is sent. Each product's `session.before` and `session.after` hook (the `[account]` table of its `factory.toml`) runs in its clone with `FOMO_PLACE=target`, in the order of `--product` (after: reversed), a failure only warns. The pod launcher takes the same options (`--product NAME=DIR`, `--cwd`, `--progress-token`, `--prompt-file`) and sets `FOMO_PLACE=pod` as before. Machine file: new `[[targets]]`. Needs `known_hosts_file`, and for Windows PowerShell 7 and `fomo-agents` on the target's path (`path_first`).

## 1.1.0

`[report]` gains an optional `usage` command, run beside `status`: the guard runs it as the work user, under the same time limit, at the first step, then at most every 10 minutes, and sends its first line through `cistore report` as a message of kind `usage` (one JSON object within 8 KB, only when it changed), and once more when it starts removing the pod. A run that fails or hangs sends nothing and delays no removal. `up` now also downloads `model-use` on every pod from the suite release it was built from, checks its sha256 against the manifest and places it at `/usr/local/bin/model-use`; a local build or a failed check places nothing and `up` warns. Also rebuilt with the shared pod `Record` that gained an optional `usage` field. A project with no `usage` line behaves as before. Needs a suite release that carries `model-use`.

## 1.0.1

Rebuilt with the shared broker package, whose generated config now also carries the `models.login` service (the Monitor serves it to agents). No change in what this tool does.

## 1.0.0

`dev-pod up` no longer passes `--user-settings` to `fomo-agents install`, which has no such flag any more (it comes with this suite's `fomo-agents` 1.0.0, the one `up` downloads): a pod no longer gets the orchestrator model `[agents.<harness>] model` in the work user's own settings, and the warning about two repositories naming different models is gone. Changes to know: a pod session loads `.fomo/` and gets that model only through `fomo-agents run <harness>`; started plainly, a harness uses its default model, and `claude` needs `--plugin-dir .fomo` to load `.fomo/`.

## 0.9.0

`dev-pod up` reads the `factory.toml` of every repository in `repos` (it read the first only). Each one with an `[agents]` table gets `fomo-agents install --project` run as the work user in its clone, and no home-folder install; the other repositories are untouched. It writes no environment variable (Claude Code's first start needs the project's tracked `.claude/settings.json` to carry `env.CLAUDE_CODE_SYNC_PLUGIN_INSTALL` = `"1"`; `fomo-agents check --project` warns without it) and passes `--user-settings`, so the orchestrator model `[agents.<harness>] model` is written into the work user's settings and pod sessions start with it. A project-mode exit 3 fails `up` at the set-up stage; a `warning:` line of an exit 0 reaches the output. Needs a suite release whose `fomo-agents` has `--project`. The new `windows` CI job is a separate change.
Changes to know: on a pod, a repository with `[agents]` but without the tracked pointer settings gets no workflow (the home-folder install no longer runs for it; `fomo-agents check --project` names the missing pointers). `up --json` `package` can be a comma-separated list of tags, one per repository. When two repositories name different models for the harness, the later overwrites the earlier and `up` warns.

## 0.8.0

The guard sends progress entries: with `[progress] spool` in the project file (and `[report]`) it scans each spooled file with gitleaks, replaces every secret found with [REDACTED] and sends the entry through `cistore progress`, oldest first; a send that cannot be made keeps the file and holds the lease marker for at most 30 minutes past idle. A scan that cannot run keeps the file unsent. A file over 32 KB (or whose text is over 16 KB), that is no entry or that the relay refuses moves to `refused/`. The report gains `progress_unsent`, `progress_refused` and `progress_redacted` (a count, never what was redacted). The pod needs `gitleaks` and `jq`.

## 0.7.0

`up` places the Factory workflow package when the project's `factory.toml` (at the root of the first of `repos`) has an `[agents]` table: after the set-up and the `--latest` update it downloads `fomo-agents` from its own suite's release (checked against the release manifest; a local build or a suite without the tool is refused with a warning and `up` goes on) and runs `fomo-agents install` as the work user. The tag and the tool's warnings are printed (`--json`: `package`, `warnings`); a failing install fails `up` at the set-up stage. A harness that `agents.harnesses` does not list gets a warning and the package defaults. Projects without `[agents]` are unchanged.

## 0.6.3

No change to the installed guard: its test no longer races the report and sync it starts in the background, which failed `go test` now and then on a busy machine. Nothing to reinstall.

## 0.6.2

The dev pod idle guard no longer counts a program that is blocked with no CPU use (such as a background command left behind by a finished session) as work: it counts a program only when it is new, unreadable or its CPU time rose since the previous check. The guard also writes its state each check, which `dev_pod list` now shows. Reinstall the guard on running pods to get both; an older guard keeps the old rule and `list` falls back to its one-shot check.

## 0.6.1

The Go module path is now github.com/efi0ng/efiongs-fomo and --version reports the suite as (efiongs-fomo <suite>), after the repository rename.

## 0.6.0

`dev-pod up` takes `--asked-by` (`session`, `daemon` or `schedule`) and `--asked-for` (an issue or pull request), and sends them with the machine's host name as the pod request's `origin`, for the pod's record.

## 0.5.4

No change in what it does: it is rebuilt because the needs-you service package it includes changed (a dismissal of a question whose source is out of reach clears it at once).

## 0.5.3

No change in what it does: it is rebuilt because the needs-you service package it includes changed (a question line carries an `asked` field).

## 0.5.2

No change in what it does: it is rebuilt because the needs-you service package it includes changed (a question is named by a key, not its title; protocol version 2).

## 0.5.1

No change in what it does: it is rebuilt because the needs-you service package it includes changed (an answer whose question went is kept and shown as not delivered).

## 0.5.0

New optional `[needs_you]` table (it needs `[report]`): the idle guard runs the pod's `needs-you sync` every `every_seconds`, with its broker calls going through cistore's session (root's), never the work user's. A pod with an unanswered question is kept past `idle_minutes`, up to `keep_hours` (the pool's own limit still applies); once the question is answered the idle clock starts again. A `sync` that fails or hangs (stopped after `timeout_seconds`, at least 90, with everything it started) keeps no pod and holds up no report, idle clock or removal. The guard adds the `needs-you` program to `idle_ignore` and `idle_ignore_children` itself. Absent, nothing runs; a pod needs `needs-you` and `cistore` on it, and a needs-you file with `source = "pod.<id>"` and a `state_dir` the work user can write (no `[broker]` is read). Pods already running keep the guard they were started with.

## 0.4.0

A worktree's uncommitted files are summed up in one line, `<folder>: N uncommitted files, +A -D` (tracked changes against `HEAD` and untracked files git does not ignore), in place of one line per file. This is the text of the guard's `unpushed_detail` and of `drop` when it refuses. What counts as unpushed work, and when a pod is kept or removed, are unchanged. When git cannot count (a branch with no commit yet), the line says so and the work still counts as unpushed.

## 0.3.0

A dev pod reports its state. With `[report]` in the project file (`broker`, `driver_credentials_file`, `kind`; optional `cistore`, `status`), `up` asks the broker for a job token named for the pod and puts it in a root-only folder on the pod; the idle guard then reports every 60 s through `cistore report` (state, idle time, unpushed work, when the pod goes, the status command's JSON line) and keeps reporting after it clears the lease marker. Without a token `up` goes on and says the pod will not report. The pod needs `jq` and `cistore`. The guard looks for unpushed work every minute while idle and every 5 minutes while working; its own look and status command never count as work. `list` and `drop` are unchanged. Add `[report]` to the project file to use it; a file without it works as before.

## 0.2.1

No change of behaviour: rebuilt with the broker config of `internal/brokerconf`, which now also lets the monitor login call `cistore.reports`.

## 0.2.0

An idle dev pod shown in Herdr is removed again: Herdr's core runs `git` every minute, and the guard read that as work, so the pod stayed until its age limit. New optional key `idle_ignore_children` in the project file: those of `idle_ignore` whose own finished commands are no work either (for Herdr: `["herdr-core", "hc"]`). Without it nothing changes.

## 0.1.1

A dev pod idle with everything pushed is no longer kept by being looked at: the look at unpushed work that `dev-pod list` and `drop` run on it does not restart its idle clock. The session's own `git` still does. A pod already up keeps the guard it was given.

## 0.1.0

A dev pod idle for the project file's `idle_minutes` (for example 30) with everything pushed is removed; idle with unpushed work, it is kept; the pool's age limit (for example 12 hours) is the hard limit and removes it whatever it holds. The pool alone does not remove an idle dev pod: the guard this tool starts on the pod does.
New tool: `dev-pod up`, `drop` and `list` bring up, remove and list the pod pool's dev pods (see its README for the project file, the results and the exit codes). `up` asks for a CPU dev pod (`--gpu` for one with a graphics card), logs in as root with the pool's key, puts the caller's own SSH key on root and on the work user, uploads the project's secret files (mode 600, owned by the work user, never on a command line), then runs the project's set-up (and with `--latest` the harness's update) as the work user, so the set-up can use them, starts the idle guard, and last confirms the lease with the one renew a dev lease needs (the whole set-up must fit in the pool's `lease_minutes`; a killed `up` leaves no pod); a failure at any stage, Ctrl-C included, removes the pod and names the stage. `drop` refuses (exit 1) on unpushed work (in the listed repositories and any other under the work user's home), a look that failed or a pod that does not answer, unless `--force`; with the pool silent it clears the pod's lease marker by SSH. Needs the pool from the `pod-pool` release with dev pods, the agents' and the monitor's broker logins, and `sh`, `git`, `timeout`, `setpriv` and `getent` on the pod.
