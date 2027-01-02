# ci-box changelog

## 1.19.4

- A product is read from its repository when the path of the temporary folder has a space.

## 1.19.3

- The set-up also removes the age limit DigitalOcean gives root's password. With only the "must be changed" mark cleared, as in the last release, root's sessions and cron jobs still failed. A server that already runs is mended at its next update.

## 1.19.2

- No change to what this tool does: a package it shares with `landing` now also notes a full pass after a retest of the static checks alone.

## 1.19.1

- A new server no longer makes DigitalOcean email a root password: `start` registers one ssh key with the account, named `fomo-no-private-half`, and names it for each Droplet. Nothing signs in with it, and its private half is never written. Leave the key in the account; a start makes it again when it is gone.
- The set-up clears the "must be changed" mark on root's password, which made root's sessions and cron jobs fail. A server that already runs is mended at its next update.

## 1.19.0

- The box file setting `[droplet] broker_keys` is gone, and the broker is always made with keys. A box file with `broker_keys` has to drop the line before this release: the file is read strictly and refuses it.
- Start no central server between dropping the line and this release: until then a start, given no line, makes the broker with passwords, which this release refuses. After it, a new box installs the newest release in the range, so an older `ci-box` on a computer makes keys too.
- Every broker sign-in is with a key. A credentials file that holds only a password is refused, saying to run `ci-box computer set-up` on a computer.
- `dev-pod-settings` names this computer's own `computer_ssh_key` as the pods' key and asks for it. The shared `agent_ssh_key` is the server's alone.
- `start` no longer asks whether the pinned release and the product boxes can read a key.

## 1.18.0

- Clients, pods and product boxes find the server by its full tailnet name, so a start after a stop needs no file changed. A start is refused while a stale machine holds that name.
- A start brings no broker login and no pool key to the computer that runs it, and is refused when `computers.toml` does not list that computer. `stop` signs in with the computer's own key.
- A start names each part it will leave off; `start --check` says the same and changes nothing.
- `[droplet] broker_keys = true` in the box file gives each service and product box a key in place of a password.
- `computer add` and `status` no longer report a replaced key or a difference where there is none.

## 1.17.0

- `ci-box computer set-up` fills a computer from the ops repository: settings, secrets, keys, the private words, the Monitor's project list with its daily limits, and the pointer to the box file; an old `needs-you` copy in `~/.local/bin` is replaced.
- New: `ci-box computer set`, `import`, `remove`, `status`, `check` and `recovery-key`. `computer add` re-encrypts the secrets for the new list; its line now carries an `age=` key.
- `import` writes a name new to the readable `settings/` only when `--plain` names it.

## 1.16.2

- `ci-box box push` with a changed list of computers sees a review's pod again, and is refused while one runs. It asked the pool in a form the pool refuses, and read the refusal as no pods.

## 1.16.1

- `ci-box box push` with a changed list of computers no longer takes the list back on a healthy server. It waits about 40 seconds at most for the services that end while the broker starts and come back by themselves.
- A push that could not put the old services right still starts the landing daemon, restarts nothing when an old file could not be put back, and changes nothing when it cannot tell which services run.

## 1.16.0

- `ci-box computer set-up` makes a computer's own keys for the broker and for ssh to pods, prints the line that lists it, and writes its `pod-pool.toml`, `cistore.toml` and dev-pod machine file for the running server. `ci-box computer add` puts it in `computers.toml` beside the box file.
- `ci-box box push` sends a changed list to the running central Droplet, which takes the keys and restarts its broker. Only the list on GitHub's default branch is sent. It is refused while a test, review or landing runs, while another push runs, when this checkout is behind that branch, or when the server's release is too old; when the landing daemon does not start with the new keys, the old ones are put back.
- `ci-box start` gives a new central Droplet every listed key.

## 1.15.0

A `[[pods.repository]]` of the box file may set `registry_id`, the provider's registry credential for a private `image` (see `box.example.toml`). Without it nothing changes. A release from before this one refuses a box file or a pool file that holds the key: update `ci-box` (on this computer and the box), `monitor`, `pod-pool` and `landing` before it is set. To go back: remove the key, name an image that can be pulled without a login, and send the files again with the newer release before the older one starts.

## 1.14.0

A product box's suite job takes the commit a full run is asked for, and then has the box's copy of the product to itself. A box takes this at its self-update.

## 1.13.0

* A `[[pods.repository]]` of the box file may set `cpu_ram_gb`, the least memory of its CPU pods, together with `cpu_flavours`, the flavours that give it (see `box.example.toml`); they need `cpu_max_price_per_hour`. Without them nothing changes. A release from before this one refuses a box file or a pool file that holds them: update `ci-box` (on this computer and the box), `monitor`, `pod-pool` and `landing` before the keys are set. To go back: remove the keys, and remove the sized pods before an older `pod-pool` starts, since it does not know a saved pod's size.

## 1.12.0

A product box with no Droplet is off. A central `ci-box start` refreshes the product boxes that are up and no longer builds a missing one: only `ci-box start --product P` builds it. `ci-box status` and `ci-box status --product P` say `off` for such a box, with that command, where they said `down`. A central start that runs out of time says `not looked at` of each product box it did not reach.

## 1.11.0

A central Droplet's box file chooses the model key of the desk's reviews.

* `[review]` takes an optional `model_key_secret`, the name of the shared model key, and a `[[review.repo]]` an optional one of its own in its place. Either name must be in `secrets.box`, or the box file is refused by name.
* The set-up writes each `[[reviews.repo]]` of the daemon file with the repository's own name, else the shared one, else none. Without a name a repository's desk reviews have no paid fallback.
* Order: the release on the Droplet, and `ci-box` and the Monitor on this computer, first; then the box file's line, `ci-box box push` and a set-up. An older release refuses the new keys as unknown.

## 1.10.0

A product box has one more job, `box-update-<box>`, which takes no argument and starts its self-update, and its sudo rule allows that one command. It looks for a newer Factory release every 20 minutes, not hourly, still first 5 minutes after boot. A plain trial box has no such job.

## 1.9.0

The box file takes an account's entry as `[[dev_pod.targets]]`, which `dev-pod-settings` writes to the machine file; the extra file's entry of the same name may only add `secret_files`. It refuses a target `dev-pod` would refuse, naming the entry and key, and says when the extra file is missing. An older release refuses a box file with this table, so add it once every computer and box that reads the file runs this release.

## 1.8.0

The box file takes `[[caretaker]]` tables: a public repository whose map caretaker the central Droplet runs on its own period, with no landing queue and no product box; `status` shows each one's schedule. Caretakers may now share one caretaker App key. Install this release before the box file holds the table.

Also reads `settings.<identity>.env` from the Factory's secrets folder, after `secrets.<identity>.env` and winning over it; nothing needs to move; on Windows, a name in the checkout's `.env` and two spellings of a name in one file now match in any case.

No change in behaviour: the map caretaker settings package this tool is built with takes a new optional key.

## 1.7.3

No change in what it does: the shared GitHub package gained a read of workflow runs for `plan runs`.

## 1.7.2

The placing code it shares lets OpenCode's read-only agents run `map-check lookup` by `.fomo-bin/fomo.exe` too.

## 1.7.1

Rebuilt with the Linear client whose open filter leaves out Duplicate issues. Nothing else changes in this tool.

## 1.7.0

The box's folder is now the one its box file is in, whatever folder `ci-box` runs in: the pin there names the Factory's programs, the `.env` there this computer's files, and the log store's program and the global git setting for the denylist (`aft.denylist`, a conditional include too) are read from there. No checkout gives them any more.

Before you update: run `fomo-agents install` in the box file's folder. Its `.env` needs only the identity line (`FOMO_IDENTITY=<name>`); values stay in the Factory's machine files. With no pin there, `start` is refused before anything is created, a product box's refresh included, and a `stop` that would sweep the pool's pods is refused before it touches the Droplet (`--force` destroys it and says the pods were not swept).

A relative `SETTINGS_FILE` or `SECRETS_FILES` path in a `.env` is now taken from that `.env`'s folder. `status` takes the pages link host from `PAGES_BASE` in this computer's settings and reads no `efiongs-fomo-pages.toml`.

A `stop --wait` that gives up, or that finds the pin gone after its wait, destroys nothing and takes back its request to the daemon to start no more landings.

## 1.6.1

Rebuilt: a package it imports changed (OpenCode's read-only agents may run `.fomo-bin/fomo map-check lookup` in place of the package's `tools.py`).

## 1.6.0

* The box file may give a repository its own pod images in `[[pods.repository]]` tables (see `box.example.toml`), which a refresh writes to the central Droplet's pool file. A release from before this one refuses such a box file: update this computer's `ci-box` and the box before the file holds a table.
* A malformed image reference in `pods.image`, `pods.dev_image` or a repository table is refused.

## 1.5.0

`ci-box` works only on the boxes of a box file and no longer reads a project's `[ci_box]` settings file.

Removed: `--config` from every command, `--target` from `start` and `set-up`, and the one-box Droplet (its set-up, daemon file, `status` and `stop` lines). A command that needs a box now stops before any call unless it is given `--box` or this computer's `ci-box.toml` names one as `box_file`. A Droplet built from a settings file cannot be stopped with this release: stop it in DigitalOcean's console and remove its pods at their providers.

## 1.4.1

A product box takes a new Factory release by itself again: its self-update names the release folder to the install, which refused a folder that is no git repository. A box that runs an earlier release is brought to this one by hand once.

## 1.4.0

`ci-box memory` on a central Droplet and on a product box also sends its reading to the central broker with the box's driver login; a send that fails is one line on stderr and the command still succeeds. A one-box Droplet sends nothing. The central Droplet must be started again for its broker to take the readings.

`ci-box start --product P` on a live product box that is up no longer refuses: where its job service does not answer, it gives the box the central Droplet's logins and broker address with no rebuild, has the box's set-up apply them and starts its self-update. Where the job service answers, nothing changes. With `--region`, `--size` or `--ref` it is refused as before.

With a box file, `ci-box start` of the central Droplet now goes on to each product box once the Droplet is ready: one that is up is given the new logins, one with no Droplet is built. A box that fails does not stop the next or take the central Droplet down; the command then fails and names each such box and the command to run. The central Droplet and the product boxes share one 170-minute limit.

## 1.3.0

`ci-box` can set up and check a central Droplet, one that runs only the Factory's code, from a box file alone: a TOML file kept in a private repository that holds what that Droplet differs in (its names and size, the GitHub App, the products and their boxes, the review desk's repositories, and the names of the keys and settings to send). `cmd/ci-box/box.example.toml` is an example. No box name in it may be another's with `-<number>` added (`x` and `x-1`).

* Name the box file in `<user config folder>/efiongs-fomo/ci-box.toml` as `box_file = "/path/to/it"`, or give `--box FILE`. With neither, `ci-box` reads a product's settings as before, and `--config` still does, whatever that file names.
* `start` puts the box file on the Droplet, readable by root only, and `ci-box box push` sends a changed one, then the deploy keys; a refused push sends no key.
* A central Droplet runs only the Factory's code. Its new `ci-box provision` (its provisioning service runs it) installs `git`, `openssh-client` and `sudo`, places the Factory's release in `/srv/factory/app`, then sets the box up. Each product's repository is cloned there as data: no product script, venv, scope user or sudo rule, and no job that runs a product's code.
* The box file must say what the pool rents, in `[pods]` and `[[pods.provider]]`: the pod and dev pod images, `min_cuda`, `max_pods`, the price cap and the providers with their key names and cards. A product may add `log_prefix` (only one may leave it out) and, for its map caretaker, `[product.caretaker]`.
* `ci-box start --product P` builds a product's own box (P is its `box` or `repo` in the box file): a Droplet with the product's tag, the product's clone, its provisioning script and the Factory's job service, with no daemon, broker, pool, log store, pages or needs-you. It says ready once the box's job service answers over the broker. It needs the central Droplet up: a central Droplet's `start` makes each product box's own broker logins (its job service's, a pool agent login and a log-store driver login), and the product box's `start` takes its own over ssh, with the pool's settings and the pods' ssh key, keeping none on this computer. So a product added to the box file later needs the central Droplet stopped and started again. The product box has no bucket key. `status --product P` and `stop --product P` work on it, and the central Droplet's `status` lists the product boxes up or down after its own lines. A trial one takes `--name` and `--central` (a trial central Droplet).
* A box file's trials may serve: `start --serve` (the trial central Droplet and each trial product box) gives them the live box's keys and sets them up as the live ones, under the trial's names and pool prefixes, so a landing and a review can be tried. It is refused while the box file's central Droplet, or the box this computer's pool logins are for, is up, and no live start goes on while a serving trial started on this computer is up. `status`, `stop`, `secrets push` and `box push` treat such a trial as the live box. No other daemon may serve its repositories meanwhile.
* The product says how its box is made, in the file the box file's `settings` names: `[services] provision_script` (required), and optionally `[droplet]` `size`, `image`, `swap_gb` and `[limits]` `test_seconds`, `suite_seconds`, `check_seconds`. Any other key is refused.
* A product box keeps itself on the Factory release its host choice allows: `ci-box self-update`, run by its timer, only while no job runs; a release whose set-up fails, or whose running note cannot be written, is taken back. A central Droplet's set-up that fails leaves the pool the file it had.
* Each product has its own read-only deploy key: `[[product]] deploy_key`, a file below this computer's home folder (`.ssh/efiongs-fomo-ci-deploy` when left out, which only one product may use). `start` puts it on the central Droplet and the product's box, and `box push` sends the keys again, to the product boxes that are up too.
* A product box's settings file holds what its jobs read: the names the product's `[landing] spend_key` and `ready_key` give, where the box file's `[settings] box` lists them. `start --product` sends this computer's values, and `settings set --product P KEY=VALUE` changes one (`settable`), under the product's spend ceiling; `--once` there gives the next test alone its spend cap. On a central Droplet `settings set` refuses a name nothing there reads.
* A product box's job file runs its test, suite and scheduled checks as a product box's: the test takes the central daemon's request as arguments its `args_match` allows.

A central Droplet's daemon file names each project's product box, so its pull request tests run there, and `ci-box stop` on a central Droplet sees a running test by the products' landing notes.

On a central Droplet, `status` lists each product's schedules (its suite, checks and map caretaker) as the daemon noted them, with their records below the product's place in the log store. A product's suite or check is off until its setting gives a period in days (`SWEEP_SUITE_DAYS`, `SWEEP_<NAME>_DAYS`; 0 is off too), and `status` names the setting: list it in the box file's `[settings]` to set it. The map caretaker's period is `SWEEP_MAP_CARETAKER_DAYS` there too.

The review desk of a central Droplet needs no product clone and no product's key. `[[review.repo]]` may name a private repository's read-only deploy key (`deploy_key`, a file below this computer's home folder), which `start` and `box push` send; a product's repository is read with the product's key, and a public one needs none. The review job takes the Linear login and keys from the Droplet's own secrets file, so list them in `[secrets] box`, and the progress log's link comes from the Droplet's own log store settings.

A settings file whose `[secrets] pod_oauth` does not name two settings is now refused when it is read (a `start` failed after making the Droplet). A central `start` that finds a project's old box still up says `ci-box stop --config <its factory.toml> --name <box>`.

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
