# ci-box changelog

## 1.2.2

Rebuilt with the shared landing code, which no longer reads soak runs; no change in behaviour.

## 1.2.1

Rebuilt with the Factory's updated model list and pinned tool versions (Claude Code 2.1.358, OpenCode 2.6.7); no change in behaviour.

## 1.2.0

The links host read from the pages settings now also follows `PAGES_BASE` from the machine's settings. The box's pages set-up takes the pages repository from the release's pages file, else from the box setting a new optional `[pages] repository_setting` names (like `reader_setting`).

## 1.1.2

A `[landing]` table that still has `release_tags` is refused by name, like any unknown key.

## 1.1.1

`ci-box start` with no `--target` reads the default branch through the project checkout's own `origin`, with the login that checkout already uses, so a computer with no ssh key GitHub accepts can start the box. The Droplet still clones from the settings' address. A refusal names the `origin` address that failed.

## 1.1.0

`start` with no `--ref` clones the tip of `--target`; with no `--target` that is the default branch origin reports (said), and a start that cannot read it is refused before anything is created; the "newest tooling release" lookup and its refusal are gone, and `[landing] release_tags` is no longer read. The `tooling:` line of `status` names the commit the daemon's copy is at, not a tag. The spend ceiling that `settings set` checks is read from `origin/<target>` fetched first, not from a tag or `HEAD`. It is read from the project's `[plan] base` (the branch the daemon lands on), not from origin's default branch. The set-up keeps a machine-wide host file as well as the user's, so no empty per-user file shadows it; the audit's job command gains `--release-from <the release checkout>`.

No change in what it does: it imports packages that gained the Factory host file's place and reader (`machinedir.HostFiles`, `agentconf.ReadHost`).

The box's `start` and `set-up` make the daemon user a Factory host: its host file (no `package` line) is written in the daemon user's own home, so the package the project's script installs for that user is the Factory's range, whatever the project's `[agents] package` says. A host file the user already holds that reads is kept; one that does not parse stops the set-up with its path and the error, and is not replaced. The set-up's golden record gains the file.

## 1.0.3

No change to ci-box itself: it shares dev-pod's target settings, where a product a target does not list now gets the default clone folder `<folder>/<repo>`.

## 1.0.2

The shared identity check moved into the secrets package; no change in behaviour.

## 1.0.1

No change in what it does. It is built with the new `fomo-agents` internals, which no longer know PI (`factory.toml` lookup and the placed-tree record are unchanged).

## 1.0.0

Set-up installs the pinned map-check beside the audit program on a box that lists the audit job, so the daily map pass finds it with no project setting.

The daemon runs map-audit and map-check by bare name. A project's [daemon.audit] table no longer takes `program` or `map_check`: the reader refuses either key by name. Remove both keys, and any shim or wrapper that put map-check on the daemon's path, before taking this release.

The map pass is renamed `map-caretaker`: the job kind and task are `map-caretaker`, the box table is `[map_caretaker]`, the program set-up installs is `map-caretaker`, and the job's keys are `MAP_CARETAKER_APP_KEY` and `MAP_CARETAKER_CLIENT_ID`. No old name is accepted: a box file with `kind = "map-audit"` or `[map_audit]` is refused by name. A project renames its kind, task, table and keys in one change, and its `[daemon] tools` list renames `map-audit` too. Then it closes every open issue with an old title ("Map audit stopped", "... could not shorten ...", "... left out its edit ...", "... no good run ..") and rebuilds its box (`ci-box stop`, then `ci-box start`): a set-up rerun does not work, as it runs from the old copy.

The map caretaker job's `args_match` also allows one digits argument, a dropped pull request's number, after the run id and the card.

## 0.5.1

The built-in model price list it includes (read 2026-12-23) adds claude-opus-5-6, claude-sonnet-5-6 and gpt-6.3-astra and the OpenAI cache-write and long-prompt rates.

## 0.5.0

The default folders are the Factory's own, under one machine folder (`efiongs-fomo` in the local app data folder on Windows, in the user config folder elsewhere); an older folder is used while it exists and the new one does not. Downloaded programs start afresh in the Factory's cache folder. `AFT_CACHE` and every path setting still win.

Settings and secrets lookup: the Factory's base secrets folder is read first, then the project's files (one lookup, `secretfile.Resolve`); an empty value is unset.

Box settings: `[pc] folder`, `[users] sudoers` and `[pc] deploy_key_file` are optional (the Factory's own names, `efiongs-fomo-ci`, `/etc/sudoers.d/efiongs-fomo-ci` and `.ssh/efiongs-fomo-ci-deploy`, when left out), and `[folders] credentials` names the box's credentials folder (default `<config>/<[pc] folder>`, so a settings file that names today's values sets up the same box). This computer's CI logins are in the base's `ci` folder; the older `<local folder>/<[pc] folder>` is used while it is there and `ci` is not. `[dev_pod] model` with no `claude_token_file` names `claude.json` (the file the Monitor writes) in the base's `logins` folder; a missing `claude_token_field` is the pod's default field.

An empty `[pc] folder`, `[users] sudoers` or `[pc] deploy_key_file` is refused; the default stands only for a key left out. Environment names match in any case on Windows.

## 0.4.4

The quality package this tool imports gained the timing-log commands. What this tool does has not changed.

## 0.4.3

The ssh and tailscale programs it starts get no console window of their own when ci-box runs without a console.

## 0.4.2

Rebuilt with the landing daemon package, which now carries a project's notes (printed by `landing daemon check`, said by the daemon at start); nothing changes in `ci-box`'s own behaviour.

## 0.4.1

The suite's shared dependency list changed (the Monitor's window libraries were added), which gives every tool a new version number. What this tool does has not changed.

## 0.4.0

The box file may list a job of kind `map-audit`, with a `[map_audit]` table and a schedule whose task is `map-audit`.

* The job service file gets that kind, running `map-audit run` with paths and the names of secrets and settings (never a key), and taking only a run id and a card file name as arguments (`args_match`). The daemon file gets the schedule, and the box the pinned `map-audit` program. A box file without them gives the files it always did.
* `[map_audit]` names the audit's settings file and the review session settings (paths in the project), the secret that holds the App's client id, and, optionally, the model's paid key and the settings that hold the pod's and the model's caps in dollars. The App's key file is `secrets.caretaker_key_file`. Each name must be in the list the box is given from (`secrets.box`, `settings.box`).
* A job's `time_limit_seconds` shorter than the session settings allow (the wait for a pod, each stage, the second pass and the after command, and two minutes for the fetch and the release) is refused when the box file is read.
* `status` prints the schedule's line as it does every schedule's.

## 0.3.3

The pool's lease record can carry a list of issues a run met and a flag that its model spend was not known in full (both optional); nothing in this tool changes in what it does.

## 0.3.2

Shares the dev-pod settings code: `[commands] setup` is now optional there and `clone_from` is read; nothing changes for a project file that has them as before.

## 0.3.1

`secrets push` to a trial writes the pool's keys file with every provider's key, as the trial's `start` writes it. Since 0.2.0 it kept only the names in `[secrets] trial`, so a trial's pool stopped on its next restart for want of another provider's key. A probe of the pool that ssh could not finish is no longer taken for a stopped pool: only `systemctl is-active`'s own "not running" skips the restart.

## 0.3.0

The settings file's `[daemon] dev_bot` and `dev_email` are optional: left out, `ci-box` takes the login from the project's factory.toml (`dev_bot`) and builds the email as `<dev_bot_id>+<dev_bot>@users.noreply.github.com`. A value in the settings file still wins; a settings file that names its own `dev_bot` must name its `dev_email` too, and a blank value, or one that neither file gives, is refused by name as before.

## 0.2.0

`secrets push` (live box and trial) now also makes the pool's keys file what a start writes, from the pool settings' `key_env` names, and restarts the pool (`systemctl try-restart`, 120 s) only when the file differs or is missing and the pool is running (a stopped pool is said and takes the keys when it starts); a trial's file holds only its own keys. Its lines name keys, never values; a failed write or restart exits 1 and says the pool still runs on the old keys (a failed restart also gives the restart command).

`dev-pod-settings`: a new optional pair `[dev_pod] app_key_from` (a name in `[dev_pod.files]`) and `app_key_setting` names the file and setting that hold the dev bot's App key file, so dev pods get that key and never the checkout's own (the landing bot's); when the pair is set and the file or setting cannot be read, the App key is left out. Without the pair, the checkout's own key file is named, as before.

`dev-pod-settings`: the private word list is the file the global git setting `aft.denylist` names, else the project's `[dev_pod.files] denylist`.

## 0.1.0

First release of `ci-box`, the program that builds, sets up, stops and checks a project's CI Droplet from Windows, Mac or Linux. This release has `status`: the Droplet's line (down, or up with its size, region, uptime and cost), the tooling the box's daemon runs, the daemon's schedules, the log store's `serve` and bucket key, the job service, swap, the broker and the pool, and the agents' pages. It also has `set-up`, the Droplet's one-shot (run as root from the release's own copy): the users, the pinned programs (each checked by its sha-256), the pool's limits, the log store's, job service's and needs-you service's files, the sudo rule, every file's owner and mode and the service files, the landing daemon's file (built from the daemon's own types and checked by its own `daemon check` before the daemon's service is written), the landing clone and the tool cache, the memory timer, the optional agents' pages server (never fatal), and a put-back of the files a failed set-up may have replaced. It also has `start`, for the project's Droplet and for a trial: it refuses before it creates anything, builds the firewall, the Droplet, the box on the tailnet, the project's copy, the set-up, its files and the pod pool with its logins, and takes the box back (destroying only the Droplet it made) when it fails or is interrupted, saying so when it cannot. A trial has its own name, prefixes, short limits and folder on the computer, is sent the tree of `--ref`, may be given a locally built set-up program (`--program FILE`, put at `/root/ci-box-trial` for the project's script to run), and is given no GitHub, deploy or pages key. It also has `stop [--wait | --force] [--name NAME]`, for the project's Droplet and for a trial: it destroys only the Droplet it saw (and the firewall only when no newer box of the name needs it), ends the jobs, the pool's service and the pool's pods first with one sweep of this box's own pod prefixes (a trial's from its name alone, an empty or another box's prefix refused), never lets a job, pool or broker that does not answer keep the Droplet alive, removes a trial's folder on the computer, and ends with `left in DigitalOcean: N Droplets, M firewalls`. It also has `memory`, the one-line reading of the box's memory the Services Monitor reads. The project's facts are in the settings file its `factory.toml`'s `[ci_box]` table names; an unknown or missing key is refused by name. Exit 0 done, 1 a failure, 2 a bad command line. No secret and no reply's text is in an error or a line. It also has `settings set KEY=VALUE [--once]`, which changes one setting of the box's settings file (only a setting the project lists; a spend cap only from the floor to the ceiling of the approved revision, a bad value refused; written whole and only if the file has not changed since it was read; then a line on when the value is used), `secrets push` (the landing bot checked first, the keys' names said and never a value, a trial given only its own secrets and no GitHub, caretaker or pages key) and `dev-pod-settings [--machine FILE]`, the file the Factory's `dev-pod` reads on this computer (the project's own extra text added when its file is there), which a live `start` also writes after its pool login.
