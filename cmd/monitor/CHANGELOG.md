# monitor changelog

## 0.17.3

- Tokens reach a pod when the path of the known-hosts file has a space, as on a Mac.

## 0.17.2

- No change to what this tool does: a package it shares with `landing` now also notes a full pass after a retest of the static checks alone.

## 0.17.1

- No change to what the Monitor does: the package it shares with `ci-box` for DigitalOcean's calls has a new one.

## 0.17.0

- Every broker sign-in is with a key. A credentials file that holds only a password is refused, saying to run `ci-box computer set-up` on a computer.

## 0.16.0

- A broker that refuses the login reads "login refused", not "can't tell".
- A credentials file may hold a key in place of a password.

## 0.15.1

- Built with the module's new requirements (age and terminal input, for `ci-box computer`); nothing in what it does changes.

## 0.15.0

- Signs in to the broker with this computer's own key where the server takes it, else with the password.

The Mac window opens on macOS 26: it ended at once with "Cannot remove an observer ... contentLayoutRect".

## 0.14.0

Reads a box file whose `[[pods.repository]]` sets `registry_id`. A release from before this one refuses a box file or a pool file that holds the key: update `ci-box` (on this computer and the box), `monitor`, `pod-pool` and `landing` before it is set. To go back: remove the key, name an image that can be pulled without a login, and send the files again with the newer release before the older one starts.

## 0.13.2

Built with the landing changes for releases that need a full pass; no change in behaviour.

## 0.13.1

* Reads a box file whose `[[pods.repository]]` sets `cpu_ram_gb` with `cpu_flavours`. An older `monitor` refuses such a file: update before the keys are set.

## 0.13.0

Each product box of the box file has its own row under Runner on the Merges tab, with a Start when it has no Droplet and a Stop when it is up (a forced Stop, after a question, while the central Droplet is down). A box with no Droplet reads off and warns of nothing, and a pull request or test that waits for it says so. The central Droplet's Start reads "Start" and sits on its row, with its price an hour beside it. While that Start is on the product boxes the Monitor says it is refreshing them, and a failure there reads "Couldn't refresh a product box". A product box's failed command stays on the activity line until another command is started, and the log of a command that may still run is never pruned.

## 0.12.3

Reads a daemon file whose `[[reviews.repo]]` names `model_key_secret`, and refuses an empty value.

Reads a box file whose `[review]` or `[[review.repo]]` names `model_key_secret`. Order: the release on the Droplet, and `ci-box` and the Monitor on this computer, first; then the box file's line, `ci-box box push` and a set-up.

## 0.12.2

No change in what this tool does: it is built with the product box code, which gained the job that starts a box's self-update.

## 0.12.1

Reads a box file with `[[dev_pod.targets]]`.

## 0.12.0

Also reads `settings.<identity>.env` from the Factory's secrets folder, after `secrets.<identity>.env` and winning over it; nothing needs to move; a repository asked for by the name it had before a move or rename is now refused.

No change in behaviour: the map caretaker settings package this tool is built with takes a new optional key.

## 0.11.3

No change in what it does: the shared GitHub package gained a read of workflow runs for `plan runs`.

## 0.11.2

The placing code it shares lets OpenCode's read-only agents run `map-check lookup` by `.fomo-bin/fomo.exe` too.

## 0.11.1

Rebuilt with the Linear client whose open filter leaves out Duplicate issues. Nothing else changes in this tool.

## 0.11.0

The Droplet's Start and Stop run from the box file's folder, with the launcher there, and need no listed project that holds the Factory's package. They name the box file the window started with. They, and the update's two commands in that folder (a listed project or not), ignore any `FOMO_IDENTITY`, `SECRETS_FILES` and `SETTINGS_FILE` the Monitor inherited: the folder's `.env` names them. A pod's Drop is as before.
Where the box file's folder has no launcher, the window shows no Start or Stop, on Windows too, and `logs/monitor.log` says why once at startup. To have the buttons, run `fomo-agents install` in that folder.
The update keeps that folder's tools current: it places the Factory's package there when its `factory.toml` has an `[agents]` table, and writes the dev pod settings from there, no longer from a listed project. Where the folder has no launcher it does neither and says so in its own log; with a launcher and no readable `factory.toml`, "Last update" names a failure. The window's package lines do not show that folder's package version.

## 0.10.3

On a Mac, Remove on a rented machine shows even when no listed project has the Factory's launcher. The Monitor removes the machine itself.

## 0.10.2

Rebuilt: a package it imports changed (OpenCode's read-only agents may run `.fomo-bin/fomo map-check lookup` in place of the package's `tools.py`).

## 0.10.1

* Reads a box file or pool file that has repository tables (`[[pods.repository]]`, `[[repository]]`). An older release refuses such a file.

## 0.10.0

The Monitor reads everything about boxes from the box file and no longer reads a project's `[ci_box]`, its box settings file or its pool file. Sweeps, scheduled spend and pod records are read from the log store with the box file's own key names: each product's sweeps and scheduled spend below its `log_prefix`, counted for the listed project of its repository, and the pod records once for all products. A pod record's `PR #n` links only when the box file has one product, and a pod's row no longer names a project. A box file or log store that cannot be read shows "can't tell", and today's spend is marked as not complete. Automatic updates write the dev pod settings once, on a computer that names a box file, from the checkout the Droplet's buttons run from (the first listed project the Monitor can read), and name it as a failure when no listed project can be read. A scheduled or sweep record of today that cannot be read or decoded also marks today's spend as not complete. `monitor check` prints how the box file's pods begin, names an unreadable box file as a mistake, and no longer checks two projects' pod names against each other.

Removed: the one-box Droplet's readings over SSH (its memory journal and its landing processes). Before updating, name the box file on this computer: without one the Monitor shows no Droplet, sweeps, scheduled spend or pod records.

A session's pod is dropped from the first listed project's checkout, as the Droplet's buttons run, and a refused removal says the machine's name does not begin as the Factory's pods do.

## 0.9.2

No change in what it does: it is built with the changed self-update code.

## 0.9.1

No change in what it does: it is built with the pool's changed rental code.

## 0.9.0

With a box file, the Now tab shows each product box (up or down, cost, memory and graph), warns by name when one is down, silent or short of memory, and reads every box's health over the broker instead of ssh.

While a Start is on the product boxes, after the central Droplet is ready, the Monitor says "Starting the product boxes…" and offers the Droplet's usual Stop buttons, not the one that ends the Start. A Start that fails there says "A product box didn't start".

## 0.8.0

On a computer whose `ci-box.toml` names a box file, the Droplet of that file is read as the central Droplet: a running landing comes from the daemon's note of each product over one ssh call, not from the processes on the Droplet, since its tests run on the products' boxes. A landing that waits for its product's box shows as one, with why, unless another product's test is running, which shows instead. With no box file nothing changes.

The central Droplet's pool pods (and its trials') are named as the Factory's from the box file, beside each listed project's, so they can be dropped and removed. Sweeps and pod records are still read through a listed project's `[ci_box]` log store settings.

## 0.7.0

The header's counts, now headed "Today", are Merges, Tests and Other, and the pod-run bar has the same three parts. Soaks is gone. Other is the scheduled runs (full suites and the map caretaker).

Merges is every pull request merged today (UTC) into the target branch of a listed project, whoever merged it. A failed landing run no longer adds to it.

A count that cannot be read shows "?" and the others stay shown. While Other is "?", the figure in the bar and in the over-cap warning starts with "~".

## 0.6.1

Rebuilt with the Factory's updated model list and pinned tool versions (Claude Code 2.1.358, OpenCode 2.6.7); no change in behaviour.

## 0.6.0

The Monitor follows the newest Factory release, not a project's package: it updates with no project that has an `[agents]` table, never moves to an older release by itself (the "Last update" row says when the newest one is older), and every part of the update runs even when another fails.

Before the Monitor swaps to a new release, the new Monitor checks this PC's `monitor.toml` (a check that reads the settings and nothing else, with no window): a release that refuses the file is not swapped in, the old window is never ended, and the "Last update" row says why until Install succeeds or a newer release replaces it. Install checks again; Go back runs no check. A release that failed to start keeps its reason on the row the same way.

The "Last update" row names every failure together with a held release's reason, and keeps the held release and its Install button through a failed lookup of the newest release. A release the check refused is not kept as a Go back target. A running Monitor that refuses `monitor.toml` still updates, and the new window opens on the same settings file. The Monitor row no longer offers a newest release that is older than the running one, and a settings error never quotes a value. A held release and its reason stay on the row and the Install button after the Monitor is opened with no network, and the Monitor row says nothing newer when the newest release cannot be read or is not a release. A window that refused `monitor.toml` is no longer held back from updating for want of readings, and a computer with no place for the Factory's programs says so on the row.

## 0.5.2

No change of its own: it is rebuilt because `internal/cibox` gained the optional `[pages] repository_setting`.

## 0.5.1

A `[landing]` table that still has `release_tags` is refused by name, like any unknown key.

## 0.5.0

The Droplet's tooling words name the commit its copy is at (`tools 3f2a9c1`, `updating to 3f2a9c1…`, `tools aa11bb2 · 3f2a9c1 failed`): the daemon's copy follows the target's tip, so there is no release tag to name or to compare with the newest.

No change in what it does: it imports packages that gained the Factory host file's place and reader (`machinedir.HostFiles`, `agentconf.ReadHost`).

## 0.4.0

Monitor: a `[[project]]` in `monitor.toml` may name an `identity` (a name, not a path). Every command the Monitor runs for that project, its buttons and its update, starts with that `FOMO_IDENTITY`, so the Factory's tools read the base folder's `secrets.<identity>.env`; a checkout's `.env`, `SETTINGS_FILE`/`SECRETS_FILES` and the process environment still win for any key they set. A project with none runs as before. `monitor check` shows each project's identity. An earlier Monitor refuses `identity` as an unknown key: remove it from `monitor.toml` before going back to an older release.

## 0.3.2

No change in what it does. It is built with the new `fomo-agents` internals, which no longer know PI (`factory.toml` lookup and the placed-tree record are unchanged).

The pod feeder no longer checks the feed record's `harness` value: a record that says `pi` (written before this release) or any other value is renewed, and the value is passed on unchanged.

## 0.3.1

The Monitor carries the Factory's own logo: in its title bar, on its Windows icon (taskbar and Start menu) and, for the first time, as the Mac app's icon in Finder and the Dock. `install` writes the icon into the Mac app and refreshes it on a Mac that already had the app.

## 0.3.0

The Services Monitor says "Map caretaker" where it said "Map audit" (history rows, the pods list, the model-spend hover). It finds the caretaker's records by the task `map-caretaker` that the daemon now writes in each sweep record, not by the project's schedule name; records and leases made before (sweep and plan `map-audit`, no task) are still shown as the caretaker.

The day's spend now reads the caretaker's records whatever other sweeps came after them, and keeps the scheduled pass and its 3 reruns (it had read the newest 30 sweep records, then kept 3 caretaker ones, so a day with all four passes or many later sweeps lost some of its spend).

That read stops at the previous UTC day, so a project with no recent caretaker pass does not read its whole sweep history on every refresh.

## 0.2.1

The built-in model price list it includes (read 2026-12-23) adds claude-opus-5-6, claude-sonnet-5-6 and gpt-6.3-astra and the OpenAI cache-write and long-prompt rates.

## 0.2.0

The default folders are the Factory's own, under one machine folder (`efiongs-fomo` in the local app data folder on Windows, in the user config folder elsewhere); an older folder is used while it exists and the new one does not. Downloaded programs start afresh in the Factory's cache folder. `AFT_CACHE` and every path setting still win.

Settings and secrets lookup: the Factory's base secrets folder is read first, then the project's files (one lookup, `secretfile.Resolve`); an empty value is unset.

The Monitor's `login_folder`, `secrets_files` and `broker_login_folder` default to the Factory's `logins` folder, its `secrets` settings files and its `ci` folder when the settings file leaves them out; a default folder that is not there is not an error, and `monitor check` marks each default path "(default)".

A key written empty (`login_folder`, `broker_login_folder`, `secrets_files = []`) stays empty: the defaults fill only keys the file leaves out. The default secrets files follow the shared rules (an empty value replaces nothing, an identity that is a path is refused).

## 0.1.3

The quality package this tool imports gained the timing-log commands. What this tool does has not changed.

## 0.1.2

The Monitor no longer opens console windows when it reads the box over ssh and the tailnet, or checks the workflow package's tags with git.

## 0.1.1

Rebuilt with the landing daemon package, which now carries a project's notes (printed by `landing daemon check`, said by the daemon at start); nothing changes in `monitor`'s own behaviour.

## 0.1.0

The Monitor's buttons run, with no Python. Each one runs the Factory's own command through the launcher (`.fomo-bin/fomo`) of the checkout of the project it belongs to: Start, Stop, Stop after this run and Stop now on the Droplet (`ci-box`), and Drop and the forced Drop of a session's pod (`dev-pod drop`). Stop while the Droplet starts ends the running Start and everything it started, then runs `ci-box stop --force` and says when something is left in DigitalOcean or that it is not known. Remove machine takes a review or landing pod a warning names off its provider, after looking it up again, and refuses any name that does not begin as a listed project's pods do.

A command runs apart from the window through a hidden command of the Monitor's own program (`monitor detached ...`; it is not in the usage and a person does not run it). It writes the command's log in the state folder's `logs` (a header line, `# pid`, `# exit`), keeps the command going when the window closes and, at the command's time limit, ends it and everything it started and says so in the log. The limits are never shorter than a wait the command makes (`ci-box stop --wait` runs up to 90 minutes). A press runs only a button the latest readings offer; anything else is refused with its reason.

On Windows every button is offered. On a Mac a project's buttons are offered only where its checkout holds the launcher. Linux has no window.

`internal/jobs` can now start a command as a tree with a hidden console (used by the Monitor); the job runner and every other caller start theirs as before.

The Monitor installs and updates itself. `monitor install` copies the running program into the Monitor's own folder under its release, makes the Start menu entry on Windows or the app in the user's Applications folder on a Mac, and starts it; run again it changes nothing, and only a released build installs. With "Install updates automatically" on, and no command or merge run active, the Monitor places the Factory's package in each listed project whose `factory.toml` has an `[agents]` table, writes the dev pod settings where it has `[ci_box]`, then moves to the Monitor of the release the package names, only when that Monitor's source differs from the running one's (a release that does not change the Monitor never restarts the window). The new program is downloaded and its sha256 checked in the same run before it runs; it must report that its window is up within a minute, else the old one starts again, the reason shows on the "Factory on this PC" lines and that release is not tried again by itself (Install offers it). "Go back to vX" starts the release before this one and the one left is not installed again by itself; the last three releases are kept. On Windows the Monitor is a window program: `check`, `install` and `--version` print to the terminal that ran them.
The Mac Monitor is a release asset built on a Mac runner.

New tool `monitor`, the Factory's Monitor, for every product line from one settings file. This release has the settings and `monitor check`; the window comes later.

The settings file is `monitor.toml` in `efiongs-fomo/monitor` of the user's settings folder (`--settings FILE` names another). It lists the projects (`name`, `repository`, `checkout`, `landing`) and, all optional, `login_folder`, `secrets_files`, `broker_login_folder`, `droplet` and `[daily_limits]` (`spend_usd`, `model_usd`). An unknown key is refused by name; `~` and `%NAME%` are expanded and every path must be absolute.

`monitor check` prints each project and what would be read for it: the branch it lands on, the bots, the review marker and the beginnings of its pods' names, all read from the project's own `factory.toml`, box settings and pool file, so nothing is written twice. It names every mistake (a project listed twice, a missing checkout, two projects whose pod names begin one another, a secrets file with a line that is not KEY=VALUE), writes nothing and prints no secret's value. Exit 0 no mistake, 1 a mistake, 2 a wrong command line. A project with no landing, or no pods, is valid.

`monitor --version` prints the tool's version and the suite's. Runs on Windows, Mac and Linux with no Python.

`monitor` with no command now shows the Factory Monitor window on Windows (WebView2: the runtime must be installed) and on a Mac built with a window (a build with cgo; the release's cgo-free Mac program has none yet and says so). On Linux it says it has no window there and exits 2. `check` and `--version` work everywhere.

The window is today's look at 360 px: the header with the cost, `+ $x not Factory` and the day's run counts, three tabs (Now, Merges, History) and Settings, and the providers' balances on a line of their own above the status bar on every tab. One copy runs at a time on Windows (a second start brings the open window forward); the state folder (`efiongs-fomo-monitor` in the user's local folder on Windows, in the settings folder on a Mac) holds the window's place (centred at the first start), its two switches (`switches.json`) and the logs (`logs/monitor.log`). Buttons are not connected yet: only the Sign in buttons work.

The model logins: with `login_folder` in `monitor.toml` the Monitor renews the ChatGPT login and signs in to ChatGPT and Claude from the window's buttons, in that folder, with the same file names (`chatgpt.json`, `claude.json`), formats and lock file as the window that kept them before, so both can run at once and one renewal is made; nothing is copied. With `broker_login_folder` it feeds every pod that has a feed record there a fresh token every ten minutes (the token goes only on the program's standard input, over `ssh`, which must be on the path) and answers `review`'s request for the login (the subject `models.login`) with the token and the paid-key switch.

Settings has "Install updates automatically" (on until turned off; updates come with a later release) and "Use the paid key when the subscription isn't available" (off until turned on; shown only where the Monitor keeps the logins). A missing or damaged `switches.json` reads updates on and the paid key off.

This release adds the window libraries to the module's dependency list, so every other tool of the suite has a new version number with no change in what it does.

The Monitor now decides every word and button of its window in Go, ready for the window itself (a later release): the header with what the Factory's pods and Droplet cost now, one warning for machines doing nothing, and a second grey figure `+ $x not Factory` for rented machines that are not the Factory's (never changing the header colour); Now (Today's spend and model bars, the merge runner, pods, the CI box's memory), Merges (open pull requests and "Factory on this PC": the Monitor and the package with their versions) and History (merges, sweeps and pods of every listed project, a merge with no landing run having empty run cells). The window's title is "Factory Monitor". Nothing is shown to the owner yet and no setting changes.
