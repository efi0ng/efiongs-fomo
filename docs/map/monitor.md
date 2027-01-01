---
paths:
  - cmd/monitor
  - internal/monitor
---
# Monitor

## What it is
The Factory Monitor: one window per machine that shows what the Factory costs and is doing across every project listed in its settings file, and runs the buttons for it. One program, `cmd/monitor`, with the code in `internal/monitor/`.

* `monitor` (no command): the window (`window/`: WebView2 on Windows, cgo on a Mac, none on Linux). `words/` decides every word and button from the readings, so the window holds none.
* `monitor check`: reads the settings, each project's own `factory.toml` and the box file, names every mistake, writes nothing (`check/`, `settings/`, `project/`).
* `monitor install`: copies a released build into the Monitor's own folder, makes the Start menu entry or the Mac app and starts it. With "Install updates automatically" on, it moves to the newest Factory release (`update/follow.go`), never to an older one by itself, and "Go back" returns to the one before (`update/`). Every part of the update runs whatever another does, the Monitor step first. Where this computer names a box file whose folder holds the launcher, the update also places the package there (when its `factory.toml` has `[agents]`; once if that folder is also a listed project) and writes the dev pod settings from there. With no launcher it places nothing there, even when that folder is a listed project, writes no dev pod settings and says so in its own log, which is no failure.
* The icon (`icon/`): one drawing, `fomo.svg`, and the `.ico` and `.icns` made from it. The title bar in `window/page.html` holds an inline copy of the drawing (18 px, decorative); `cmd/monitor/rsrc_windows_amd64.syso` (icon group 1, 16 to 256 px) is the `.ico` as a Windows resource; the `.icns` is embedded (`icon.Icns`), written by `install` into the Mac app's `Contents/Resources` and named in `Info.plist` (`CFBundleIconFile`), and set as the running app's Dock icon by `window/frame_darwin.go`, since the bundle only starts a program outside it. `install` touches the bundle so Finder and the Dock take a changed icon. The entry marker holds the exe and, on the Mac, a stamp of the bundle text and icon, and an up-to-date auto run ensures the entry again: a bundle an older build made is made again.
* Readings (`sources/`): GitHub through the Factory's App, the pool, the CI box, the Droplet, the providers' machine lists, the model accounts and the project checkouts; each failed reading says "can't tell" (a broker that refused the login, "login refused") and leaves the rest shown. The Droplet is found by its tag and priced from its size's hourly price (DigitalOcean's droplet and size lists). The pool's broker readings, `pods.list` and `cistore.reports`, are asked every 60 s as the `MONITOR` login, which may ask only those two.
* Box health: the memory line, hour's graph and short-of-memory warning of each box. Where the box file's central Droplet is the Monitor's, every box's readings come in the `cistore.reports` answer with no ssh call (`sources/boxreadings.go`).
* Product boxes (`words/productboxes.go`): a row for each in the box file after the Droplet's, found by its tag (the box's name), its cost in the header, and amber warnings that name it (powered off, silent, short of memory). It is no merge runner. One with no Droplet reads `off`, with no cost and no warning.
* Product box buttons (`words/productbuttons.go`): each box has a row under Runner on the Merges tab with one button at most; the Now tab has none. Start and Stop need the central Droplet ready; while it is read and down, a box that is up offers a forced Stop, which asks first. No Stop of the central Droplet is offered while a box's Stop runs.
* The box file (`project/central.go`) is all the Monitor knows of boxes: with none it shows no Droplet, sweep, scheduled spend or pod record, and takes no provider machine as the Factory's. A central Droplet's landing test is read from the daemon's note for each product in one ssh call, never from its processes (`sources/boxnotes.go`); one that waits for its product box says so, and of several only one shows: the first in box-file order that runs, else the first that waits. The Start and Stop of the Droplet and of each product box run from the box file's folder, with the launcher there, and name the window's box file to `ci-box` with `--box`. They need no listed project that holds the Factory's package (`monitor.toml` still lists at least one project); a pod's Drop runs from the first listed project's checkout. The box file's pool's pods and its trials' are the Factory's, in no project's name.
* The log store (`sources/boxlogs.go`) is read with the box file's key names and the Monitor's secrets: sweeps and scheduled spend below each product's `log_prefix`, for the listed project of its repository; pod records once, at the root, with a `PR #n` link only when the box file has one product. A box file or store that cannot be read says "can't tell", and today's spend is not shown as complete.
* Buttons (`launch/`, `commands/`): each runs the Factory's own command through the launcher of the project's checkout (the Droplet's and the product boxes': the box file's folder), apart from the window, with a log in the state folder's `logs`. A rented machine's Remove is the exception: the Monitor's own program asks the provider, so a Mac offers it with no launcher in any listed checkout, while a Mac offers a pod's Drop only where the first listed project's checkout holds the launcher. A `[[project]]` may name an `identity` in `monitor.toml` (a name, refused when a path): every command run for that project, a button's (through the hidden wrapper, which hands it on to the inner commands) and the update's tool runs, has `FOMO_IDENTITY` set to it in that command's environment only, over whatever the Monitor's own holds. That picks only the base folder's `secrets.<identity>.env` and `settings.<identity>.env` for the Factory's tools; a checkout's `.env`, `SETTINGS_FILE`/`SECRETS_FILES` and the process environment still win for any key they set; a project with none runs with the Monitor's environment as it is, and the Monitor's own `secrets_files` default is unchanged. `monitor check` shows it. The Droplet's and product boxes' buttons, and the update's runs in the box file's folder, start without `FOMO_IDENTITY`, `SECRETS_FILES` and `SETTINGS_FILE`: that folder's `.env` names them.
* Without the launcher in the box file's folder the window shows no Start or Stop and no words about it, on Windows too; `logs/monitor.log` says why once at startup.
* The pool broker's login is this computer's key, `monitor.nk` beside the `monitor.json` that settings name (`internal/brokerlogin`, [pod-pool](pod-pool.md)).
* Logins (`logins/`, `chatgpttoken/`, `broker/`, `podfeed/`): renews the ChatGPT login, signs in to ChatGPT and Claude (the Claude login file is `claude.json`, shared with `dev-pod-settings`), and feeds pods a fresh token.

## Runs on
Windows and Mac with a window; Linux runs `check`, `install`, `--version` and the hidden `check-settings` (the settings load only, no window) only. No Python.

## Used by
The owner at the machine; the Factory's other tools only through the commands its buttons run ([ci-box](ci-box.md), [dev-pod](dev-pod.md), [pod-pool](pod-pool.md)) and the login receiver [pod-login](pod-login.md). Releases of the Monitor go out with the suite ([release](release.md)).

## Touches
The settings file `monitor.toml` and the state folder (`state/monitor` in the Factory's machine folder, or the older `efiongs-fomo-monitor` while it exists and the new one does not; `switches.json`, the window's place, `logs/`, the update state and kept releases); projects' checkouts and their `factory.toml`; the box file and the machine file that names it; GitHub, the pool's broker, the providers' APIs; the model login files. `internal/jobs` starts hidden command trees ([job-runner](job-runner.md)).

## Gotchas
* The window's package lines do not show the package version in the box file's folder.
* `login_folder`, `secrets_files` and `broker_login_folder` left out of `monitor.toml` default to the base's `logins`, the base's secrets files (`secretfile.BaseFiles`) and `ci` only when the key is absent from the file (an explicit `login_folder = ""`, `broker_login_folder = ""` or `secrets_files = []` keeps that reader off); `monitor check` prints each with " (default)". A default folder that is missing is no error, and these three have no old-folder fallback ([factory folders](factory-folders.md)).
* A project with no landing reads its review marker and bot logins from `review.toml` `[github]` at its checkout root; `factory.toml`'s bots win.
* GitHub's matching-refs endpoint ignores paging and returns every tag. The Factory release reading is one conditional (ETag) GET of it: an unchanged answer is a 304 and costs none of the App installation's 5,000 an hour [off-repo]. A paging loop over it never ended and used the whole limit within the hour.
* Paged readings stop with "can't tell" after 50 pages; a provider machine list (RunPod cursor, Vast.ai `next_token`) stops with an error on a repeated cursor or after 50 pages.
* A command log whose name is taken moves a millisecond on (create-exclusive), so no log overwrites another and names still sort by start.
* The map caretaker's sweep records are found by their `task` (`map-caretaker`) under any schedule name, never by the project's name for the schedule; the day's spend reads sweep records newest first, counting every caretaker pass that rented a pod, with no cap (a closed pull request's record or a refused pass is no run), and none that started before the previous UTC day (those are not read). One read-only mapping shows records and leases made under the caretaker's earlier name as the caretaker; the words say "Map caretaker".
* A pod's report more than 3 minutes old reads "can't tell".
* A provider in the pool's `failed_providers` gives one amber warning "<Provider> isn't answering the pod pool."; none when the pool itself cannot be read.
* A sweep result `running`, `lost` or `refused` is not shown as a failure (nothing a person can fix from the row; a refused one says why); `red`, `gone` and `failed` are.
* The model-spend bar and its cap count money plus subscription estimates; the totals under the bar are money only.
* Today's spend sums only the newest UTC day among projects; a daily limit of 0 shows the figure with no bar and never warns.
* The header's Merges counts the clock's UTC day, so just after midnight Tests and Other can still be the previous day's.
* Each repository's pull requests are read as one page by last update: with more updated in a day, the header's Merges counts low.
* Tests and Other share one reading and Merges needs the History comments: unreadable comments or one malformed cost marker show "?" even for a knowable count (accepted).
* A repository that cannot be read puts "can't tell" in the Pull requests note and leaves the others' rows shown, with no count.
* Go back checks the kept program's sha256 against its release's manifest in that run before it swaps, and refuses otherwise.
* No Remove button for a machine whose removal runs.
* A central Droplet's Start goes on to the product boxes after it prints `cibox.ProductBoxesLine` ([ci-box](ci-box.md)). From that line the Droplet has no starting phase and Stop is the usual one. A forced stop offered before the line and pressed after it ends and forces nothing while that Start runs; once the whole Start has ended it still forces.
* The powered-off and silent warnings for product boxes are off while the central Droplet is down, unread or starting, or any Start of it runs, and for a box that is itself starting or stopping. Silent stays off 3 minutes after a Start that reached them.
* A box's figures and memory warnings need the newest ask answered by a `serve` that has listened for 3 minutes; otherwise they read `can't tell` though the graph stays.
* A product box's button needs the command logs read: unread, nothing says no command runs.
* A powered-off product box reads down and its cost stays in the header. One with no readable price keeps its state and health, and the header says it can't tell all of the cost.
* `box-memory.jsonl` holds the Droplet's readings only. A Monitor closed for over an hour leaves a gap in it.
* Matching today's window by design: Stop while the Droplet starts still runs the forced stop when the start could not be ended, and says so; the Pods count counts every row, a pod only the pool lists included.
* Update and Go back say a line when the desktop entry could not be repointed at the running release; they do not pass it over.
* The page's browser tests draw the model's JSON files: a change to the model changes them ([monitor page tests](monitor-page-tests.md)).
* The pod feed (`podfeed/`) passes a feed record's `harness` through unchecked and renews every record the same way, so a record written when PI was run (`harness` `pi`) keeps being renewed; [pod-login](pod-login.md) ignores the value. Old PI sessions and spend still show in the history and spend cells under the `PI` word.
* A build with no release tag never updates, and only a released build installs.
* Before it swaps, the update runs the downloaded program's `check-settings` (30 s) on the sha256-checked download, before it is placed in `releases/`: any outcome but exit 0, a release with no such command included, refuses the swap and holds the release; nothing is placed, so it takes no kept-release slot and Go back cannot pick it; Install downloads it again. The refusal reason is on the "Last update" row beside any part's failure, kept in `update.json` `reasons` beside `held`, until Install succeeds or a newer release replaces it. A Monitor from before keeps reading `held`. Install checks again; Go back does not. Only the update reads `monitor.toml` and the projects' `factory.toml`, and only after the Monitor step; Install and Go back never do. Install and the held reason come from the held list (the newest held release tag newer than the running one), not from a "latest" reading.
* GitHub's "latest" can be older than the running release (a take-down, a republished tag): the Monitor stays, the row says so and the run fails with "Not updated:". A "latest" that is no release tag or cannot be read leaves it as it is and is named.

## Avoid
* A Droplet or product box command that takes its folder, launcher or identity from a listed project, or inherits the Monitor's identity or file pointers.
* A second drawing of the icon, or a separate small one: the full drawing at every size, anti-aliased (owner). Change `icon/fomo.svg`, then remake the `.ico`, `.icns`, `.syso` and the page's copy; no generator is kept: the `.ico` and `.icns` were packed once from PNGs rendered by headless Chrome from the drawing, and the `.syso` from the `.ico` with `rsrc` (`-ico fomo.ico -arch amd64`).
* Paging the matching-refs endpoint, or any GitHub read that is not conditional on a list that rarely changes.
* Taking the Monitor's release from a project's package, or from its place in `monitor.toml`.
* A request loop with no page bound: every paged read has the 50-page stop.
* A secret, token or login value in a log, an error or a command line.
* Writing to a project's checkout or a provider from a reading; only a pressed button acts.

## Removed
* The Droplet's buttons and the dev pod settings run from the first listed project (`Resolver.BoxProject`, the update's `NoButtons`): both use the box file's folder.
* The readings of a project's own box (the one-box mode): the ssh read of the memory journal and the `pgrep` landing reading. Box health comes over the broker and a landing from the daemon's notes.
* Reading `[ci_box]`, a project's box settings and its pool file, with each project's own pod names and the check that they do not overlap: the box file says all of it.
* The Droplet line's tag, "<tag> out" and amber "behind" words: the Droplet's copy follows the target's tip, so the line names commits (`words/tools.go`, `tools.json`'s `commit` and `failure.commit`).
* `internal/monitor/podfeed/hide_*.go`, the Monitor's own hiding helper: every program it starts goes through the starter ([program starts](program-starts.md)).
* The Monitor following the first project's package pin (`Pin`, `PinOf`, `pinned`, `firstWithAgents`): it follows the newest Factory release.

## Quality
* **What matters most:** reliability first (a reading that fails says "can't tell" and never shows a wrong figure; no request loop), then compatibility (Windows, Mac and Linux), maintainability, performance.
* Tests hold the number of GitHub requests of each reading, cold and warm (`internal/monitor/sources`).
* The page is also drawn in Chromium and WebKit from models these Go tests make and keep equal to testdata ([monitor page tests](monitor-page-tests.md)).
* Only the owner can check the window's look on the machine and the real release install.
