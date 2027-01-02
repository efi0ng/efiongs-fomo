# landing changelog

## 1.15.1

The shared reader of pytest output takes the failed tests from the last short test summary, not the first. Nothing else changes in this tool.

## 1.15.0

- A full pass now holds through a retest of the static checks alone (`[landing] prose_only`), so a release with `full_pass = true` asked for after such a landing needs no new full run. It holds only when the pull request is unchanged since the earlier test, the landing bot's newest result on it leads to a full pass, and the target was merged in cleanly with only prose changed since. Retests that ran before this release are not counted.

## 1.14.1

The review result the tool shares with `review` gained `left_out_note`; nothing else changes.

## 1.14.0

- Every broker sign-in is with a key. A credentials file that holds only a password is refused, saying to run `ci-box computer set-up` on a computer.

## 1.13.0

- A broker credentials file may hold a key in place of a password.

## 1.12.2

- Built with the module's new requirements (age and terminal input, for `ci-box computer`); nothing in what it does changes.

## 1.12.1

- Signs in to the broker with a key where one lies beside the login file.

## 1.12.0

Reads a pool file whose `[[repository]]` sets `registry_id`, so a private `image` can be rented for a landing. A release from before this one refuses a box file or a pool file that holds the key: update `ci-box` (on this computer and the box), `monitor`, `pod-pool` and `landing` before it is set. To go back: remove the key, name an image that can be pulled without a login, and send the files again with the newer release before the older one starts.

## 1.11.0

A release line made on request may say `full_pass = true`, with a `.md` changelog: it then makes its tag only when the whole suite passed on the tree of the commit released, or on a commit it differs from only in what the scope command calls nothing to test. `landing request-full-run [COMMIT]` asks for a full run of any commit of the target, with nothing committed. `[landing] full_run_pod` (`cpu` or `gpu`) names the pod such a run rents. A full run has the product box's copy of the product to itself: no test, suite or check of that box runs beside it; each waits for the other, so landings wait for the whole of a full run, at most the box's `suite_seconds` (2 hours unless the box's settings say otherwise) and the few minutes until a waiting test is asked again. A failure the suite's own rerun cleared counts as a pass, as it does for a landing. A test with nothing to run now records its tree in every project; no verdict changes. A project with no `full_pass` line is as before. Passes are noted from when the setting is on: earlier runs are not counted.
A release request is no longer refused when git or GitHub could not tell (the target or its tags could not be fetched or listed, or the commit could not be placed on the target): it stays and is tried again.

## 1.10.1

* Reads a pool file whose `[[repository]]` sets `cpu_ram_gb` with `cpu_flavours`. An older `landing` refuses such a file: update before the keys are set.

## 1.10.0

While a project's product box does not answer, the daemon starts nothing of that product and files nothing about it: its map caretaker waits and uses up no day, closes no pull request and files no issue, and its pull request is not merged. After such a silence, the issue for days with no good run waits until the caretaker's schedule has a newer record. A `[[caretaker]]` entry behaves as before.

## 1.9.0

A daemon file's `[[reviews.repo]]` takes an optional `model_key_secret`: the name of the secret that holds that repository's model key. Without it the repository's desk reviews have no paid fallback. An empty value is refused by name. Install this release before a daemon file names the key: an older one refuses it as unknown.

An empty `model_key_secret` is refused in any spelling of its case (`Model_Key_Secret`).

## 1.8.0

The central daemon, when its file has an `[update]` table, asks each product box to update itself each time it starts, and again whenever a test waits because the box runs another or an older Factory release; such a wait also makes it look for a newer release at once. A waiting test is asked again after at most 4 minutes, and the looks for a newer release or project tip run every 20 minutes instead of every hour.

## 1.7.0

The daemon's file takes `[[caretaker]]` tables (`repo`, `checkout`, `dir`, `work`, `log_prefix`, `client_id`, `key_file`, `kind`, `days`): a repository with a map caretaker and no landing queue, and such tables alone make a daemon file. With `land` on, the daemon turns auto-merge on and approves a recorded caretaker pull request inside its limits as the file's App, and GitHub merges it; one still open 6 hours after that, or 6 hours old with its auto-merge or approval refused by GitHub for an hour, which the owner never asked to change, is closed as a failed run. An entry whose own check fails does not hold back the daemon's update. Its issue titles end with the repository's name in brackets. `daemon check` lists each entry. The caretaker of a landing project now reads the reviews of its own pull requests only. Install this release before a daemon file gets such a table: an older one refuses it.

Also reads `settings.<identity>.env` from the Factory's secrets folder, after `secrets.<identity>.env` and winning over it; nothing needs to move; an App whose client id is not the one the identity's own files name is now refused; on Windows, a name in the checkout's `.env` and two spellings of a name in one file now match in any case; a repository asked for by the name it had before a move or rename is now refused.

A project's map caretaker settings may name `principles_file` and leave `principles_card` out; the daemon reads such settings, and treats a principles file that is one of the cards as protected. Settings without the key behave as before. Install this release before a project adds the key: an older one refuses it.

## 1.6.5

No change in what it does: the shared GitHub package gained a read of workflow runs for `plan runs`.

## 1.6.4

The placing code it shares lets OpenCode's read-only agents run `map-check lookup` by `.fomo-bin/fomo.exe` too.

## 1.6.3

The scheduled tasks no longer count a Duplicate issue as open when they look for an issue to comment on.

## 1.6.2

A relative `SETTINGS_FILE` or `SECRETS_FILES` path written in a checkout's `.env` is now read from that checkout's folder, not from the folder the command runs in. Absolute paths and paths set in the environment are as before.

## 1.6.1

Rebuilt: a package it imports changed (OpenCode's read-only agents may run `.fomo-bin/fomo map-check lookup` in place of the package's `tools.py`).

## 1.6.0

* Reads a box file or pool file that has repository tables (`[[pods.repository]]`, `[[repository]]`). An older release refuses such a file.
* A landing names its repository to the pool, and says when its pod has the pool's default image.
* The cost comment of a review it answers says when the run used the pod's OpenCode because the pinned one could not be installed.

## 1.5.0

A project's test, suite and checks run on its product box only, and the Factory's release lives in a folder of its own only.

Removed: `landing run`; running `landing test`, `suite` or `scheduled-check` without `--box-jobs` and `--factory` (they now refuse the command line and run nothing); the daemon's own test, suite and check runs; and the self-update's install into each project's copy, with the `daemon check` note about copies on different releases. A daemon file must name every project's `box` and, in an `[update]` table, `release`: one that does not is refused by name. The file a central Droplet's set-up writes has both.

A self-update whose install fails after placing the new package puts the earlier one back.

## 1.4.2

A daemon whose Factory release is in a folder of its own (`[update] release`, a central Droplet) takes a new Factory release by itself again: the self-update names that folder to the install, which refused a folder that is no git repository. A box that runs an earlier release is brought to this one by hand once.

## 1.4.1

Rebuilt with the shared broker-config code; no change in behaviour.

## 1.4.0

The daemon's file may name, in `[update] release`, the folder that holds the Factory's release. The self-update then installs there alone, and a project's copy is only read and moved: nothing of the release is put in it and no program of it is run, and a set-up that fails puts the release folder's tooling back. Without the key, nothing changes.

The self-update's code also serves a box with no daemon (a product box). The daemon's own update is unchanged.

On a product box, `landing test` (with `--box-jobs` and `--factory`, which the box's set-up writes) takes the central daemon's request as `--request-NAME=VALUE` arguments instead of `landing.json`, brings the product's clone to the request's target commit before running anything from it, publishes its stages and its end on the box's subjects, keeps its record in the run's own folder of the log store (`runs/<run id>/record.json`) with a job token, and needs no App key and no bucket key. It reads its pods with the `pod-check` the Factory release in `--factory` pins, so the product places no Factory package in its clone. No product command gets the job's logins in its environment. The job reads the box's own `spend_key` and `ready_key` settings, whatever their names begin with. A request of another Factory release or version, or a clone busy at another commit, ends with 40 and runs nothing. `suite` and `scheduled-check` there hold the clone at the target's tip. With no `--box-jobs` nothing changes.

A daemon file's project may name its product box (`box`): the daemon then starts the project's pull request test on that box's job service over the broker, writes the box's stage words into its note, and posts the result from the job's record in the log store, with the status and comment unchanged. A box on another Factory release, with its clone held or not answering, is waited for: no status or comment, no try used, and it is asked again later (1 minute, doubling to 15); the note and the log say why. A box that does not answer holds back neither the daemon's update nor a stop.

The scheduled jobs of a project with a product box that run its code now run there: its full suite (when its `factory.toml` has `[daemon.suite]`) and each `[[daemon.check]]`, which the daemon takes from the project's copy, so the daemon's file lists only the map caretaker's schedule and, in `periods`, the `SWEEP_..._DAYS` periods: a suite or check with none, or 0, is off. The answer comes back over the broker and the log store, and the suite's record is copied to the project's `log_prefix`. A box that does not answer keeps the day unused; one that cannot run the job (another release, its clone held) gets a refused run, with no issue, tried again the next day. On a product box `suite` and `scheduled-check` take the daemon's request as arguments, and `scheduled-check` also takes `--factory`, `--cistore`, `--cistore-config` and `--cistore-secrets`, and leaves its answer in `--dir`/`scheduled-checks/NAME`. A run stays running, and is asked again, while the box answers for another job or the suite's record cannot be copied. A pull request retargeted while its test waits for the box ends the wait. Product commands on a product box keep `HOME` and other settings that name a place below the job user's home.

A daemon file's `[[reviews.repo]]` may name the repository's own deploy key (`deploy_key_file` with `ssh_command`). The review desk fills `@DEV_BOT@` and `@DEV_EMAIL@` from the repository's `factory.toml` where the daemon file has no value, and refuses, by name, settings that keep one of its marks unfilled.


The scope command's JSON output may name the pod to rent in `"pod"`: `"gpu"` or `"cpu"`. For `"cpu"` the run leases a CPU landing pod (no card), under the same spend cap and lease rules; where the pool gives none, it goes on with a card pod and says so. With no field, a failed scope or `"gpu"` the run rents a card pod, as before; any other value gets a card pod too, and the run says which. An uncovered path and the host's floor keep the word. A scheduled full suite runs no scope and rents a card pod. The pod's `POD_CARD` is the CPU flavour, such as `cpu5c`.

A daemon whose file names `[update] release` (a central Droplet) takes its Linear login, for the issues its schedules file, from that folder's `.env`, which names the box's secrets file, never from a project's copy.

## 1.3.0

A pull request's total cost no longer counts soak runs, including a soak cost already posted on it.

`soak_marker` in `[daemon]` of `factory.toml` is no longer read. It may be removed once every copy of `landing` and `monitor` that reads the file has this release: an older one refuses the file without it.

## 1.2.1

Rebuilt with the Factory's updated model list and pinned tool versions (Claude Code 2.1.358, OpenCode 2.6.7); no change in behaviour.

## 1.2.0

`[landing] release_tags` is refused by name, like any unknown key: no project has it any more. The `daemon check` note that said to remove it is gone.

## 1.1.0

The daemon's copy of each project follows the tip of the project's target branch, not a release line's tags. A merge the daemon settles moves it at once (no poll); a look once an hour is the fallback, and the look for a newer Factory release is hourly too (it lists the package's tags and reads the Factory's range file, and installs only when a newer release is allowed). A move of the project alone checks the moved settings with the running program and restarts nothing, runs no set-up and replaces no program; a tip that fails the check is put back, recorded in `update-failed.txt` and not tried again until the target moves. The loop rereads its facts and settings from the copy at each pass, and builds what it wires from them (scheduled checks, audit landing, release lines, the bot name and email) again when the copy is at another commit; a copy it cannot be built from leaves the old wiring. The spend ceiling is read only from `origin/<target>:factory.toml`, fetched just before; the `HEAD` and tag paths are gone. `[landing] release_tags` is accepted and ignored (`daemon check` says to remove it) and is no longer required; a `when = "landing"` release line still makes its releases but no longer moves the copy. `tools.json` and `updating-from.txt` name commits where they named tags: `tag` is gone, `failure` has `commit` for `tag`, and `package_failure` no longer has `tags`. A spend ceiling or a tip is never read from a ref that could not be refreshed (a fetch that only meets another fetch's lock is retried), a move that could not be put back keeps its undo record, the undo waits for no job under the start guard, and a pod the daemon rents takes the Factory release the daemon runs (noted in `.fomo.running` beside `.fomo`), not a candidate its copy holds. `daemon check` also says when the box's host choice holds it below the Factory's range. A fetch whose ref lock never clears counts as fresh only when the ref moved meanwhile, otherwise the spend ceiling is refused and no tip is moved to. A move is journaled (the note, then `updating_to`) before the copy is touched and cleared in the reverse order; a copy left on a tip that failed its check (the put-back failed) stops the pass's other moves and keeps the job-start hold until the undo succeeds. The startup undo of a move cut short waits for no job to run, like the in-pass undo. `update-failed.txt` now names the project: `<repo> <commit>` (a line of one commit, from an earlier daemon, holds for every project). A Factory install that fails in a later copy puts the earlier copies' `.fomo` back (kept as `.fomo.undo` during the install), and the running-release note is written before the program is replaced: a note that cannot be written stops the update.

No change in what it does: it imports packages that gained the Factory host file's place and reader (`machinedir.HostFiles`, `agentconf.ReadHost`).

A pod the daemon rents is made a Factory host before the start script runs: the machine-wide host file names the Factory release the daemon runs, so the project's own install on the pod places that release. The shared-package guard of the self-update and `daemon check` says the copies should hold the box's one choice.

## 1.0.2

The shared identity check moved into the secrets package; no change in behaviour.

## 1.0.1

No change in what it does. It is built with the review packages, which no longer know PI (a review file needs `harness = "opencode"`).

## 1.0.0

The daemon runs map-audit and map-check by bare name (set-up installs both in the box's program folder). A [daemon.audit] table with `program` or `map_check` is now refused by name. Remove both keys, and any shim or wrapper that put map-check on the daemon's path, before taking this release.

The map pass is renamed `map-caretaker`: the task is `map-caretaker`, the daemon runs the bare program `map-caretaker`, and the issues are titled "Map caretaker stopped", "Map caretaker could not shorten ...", "Map caretaker left out its edit to ..." and "Map caretaker has had no good run for N days". The project's `[daemon.audit]` table becomes a list, `[[daemon.caretaker]]`, whose one entry has `name = "map"` and the keys the table had; until projects define their own caretakers the daemon refuses any other name, a second entry or an entry with no name, each by name. A project renames its schedule's task and its table in one change, closes every open issue with an old title (the renamed daemon no longer sees them, so it would audit those cards again and could file a second issue), and rebuilds its box (`ci-box stop`, then `ci-box start`).

A box that has not moved refuses this release once: its daemon file lists the tool `map-audit`, which the new pin lacks, so the daemon's self-update records the release as refused and stays on its own, instead of trying it again at every look. A project whose range takes any release (or `>=`) sees the same until it moves the same way.

Each sweep record the daemon writes now carries the schedule's `task` (the map caretaker's own conflict, failed and stop records too), so the Services Monitor finds the caretaker by it whatever the project names its schedule.

A caretaker pull request closed because it conflicts with the target (GitHub marks it unmergeable, or the daemon's own update from the target left "Merge conflict") is recorded `conflict`, not `failed`, with its pull request, branch, head and card, and its close comment says the card runs again. A `conflict` record does not count toward the two failures that stop the caretaker, and its run is not a good run, so a card that conflicts every time still files the "no good run" issue after the set days. Red tests, a broken limit and a refused merge that is not a conflict are recorded `failed` as before.

A conflict close starts its card again at once, with the dropped pull request's number as the job's third argument, instead of waiting for the next scheduled day: "one card reviewed each day even if conflicts stop the first attempt". The newest `conflict` record with no run after it is due whenever the UTC day's cap allows, once nothing holds the caretaker (no stop issue, no open caretaker pull request, no open issue on the card, no update hold). On a UTC day with no attempt yet it is that day's run, the period or not, and costs nothing extra. Otherwise it is a rerun: its own claim (`sweep-days/<name>/<day>-rerun-<conflict run id>-<n>.json`), its own job id (the day's, then `-rerun-<n>`) and a record marked `rerun` (the pull request) and `again`. This is the one exception to one attempt a schedule and UTC day: at most 3 reruns start on a UTC day, counted from the records whatever they ended as (lost and refused included), so a restart keeps the count and the most a day pays for is 4 passes. A rerun's claim left with no record (a crash after the claim) is waited for 10 minutes and then passed over, so it does not hold the day's other reruns. A conflict found while its run is still going is closed once the run's result gives the card; GitHub's unmergeable verdict is a conflict even when red tests were reported before it; a conflict whose close failed is retried after a restart; the "no good run" count reads the records of every configured day at the most a day writes. A conflict whose card is not recorded (its `ok` run was never written) makes no rerun; the usual pick runs. Approval-free landing is unchanged.

## 0.7.1

The built-in model price list it includes (read 2026-12-23) adds claude-opus-5-6, claude-sonnet-5-6 and gpt-6.3-astra and the OpenAI cache-write and long-prompt rates.

## 0.7.0

The default folders are the Factory's own, under one machine folder (`efiongs-fomo` in the local app data folder on Windows, in the user config folder elsewhere); an older folder is used while it exists and the new one does not. Downloaded programs start afresh in the Factory's cache folder. `AFT_CACHE` and every path setting still win.

Settings and secrets lookup: the Factory's base secrets folder is read first, then the project's files (one lookup, `secretfile.Resolve`); an empty value is unset.

## 0.6.0

`landing change-files WORKTREE TARGET PLAN` is a submit step: it names each change file the branch needs and lacks (from the `[[daemon.release]]` lines of the worktree's factory.toml, which is all it reads) and refuses a change file of the branch whose first line is not MAJOR, MINOR or PATCH or that has no notes; exit 1 with one line per fault, 0 when none, 2 for a wrong command line or settings. `landing change-files --check PATH...` checks only the format of the files named. `landing request-release` now signs the tag push in as the App when `.fomo-bin/fomo.exe` exists, as it does for `.fomo-bin/fomo`.

The landing judges a suite's flaky verdict itself, after the pod, for a pod that leaves it to the landing: the pod's result.json carries `judged_by = "landing"` and the exit statuses (`suite_rc`, and `rerun_rc` and `rerun_s` when it reran), and its results folder holds the timing logs `suite.jsonl` and `rerun.jsonl`. The landing writes `failed_tests`, `flaky_accepted`, `flaky_expired`, `rerun_passed` and `rerun_failed` from them with the merged commit's known-flaky list and the project's `[quality] tests_failed_status`; a missing or unreadable status is red, never 0, and a list it cannot read excuses nothing. A pod that judges itself lands as before. The figures and `after_pass` (`LANDING_LOG`) take the suite's log by its name, never the rerun's.

## 0.5.3

Starts its programs through the Factory's command starter, so a program started by one with no console window opens none. Nothing else changes.

## 0.5.2

`[daemon.audit] land = true` with no `map-audit` schedule in the daemon's file no longer refuses the project: `daemon check` passes with a note that no audit lands, and the daemon says it at start. A release that turns `land` on and adds the schedule now installs.

## 0.5.1

The suite's shared dependency list changed (the Monitor's window libraries were added), which gives every tool a new version number. What this tool does has not changed.

## 0.5.0

A schedule's task may start its job with arguments, add named fields to the run's record, and say why a due run cannot start now; that run is recorded once as refused and the period stays free. Schedules that exist keep their records.

A schedule with `task = "map-audit"` (a project's `[daemon.audit]` table: its map audit settings file, the issues' labels and priority, optional days with no good audit, default 3) runs the map audit one card a day: the card is chosen with `map-audit next`, a card with an open issue of the audit is skipped, the job gets the run's id and the card, and the record keeps the branch, pull request, pushed commit and card. An audit pull request GitHub cannot merge, or the merge side says cannot land, is closed with a comment, its branch deleted, counted as a failed run and replaced; one the owner asked changes on waits. Two paid failures in a row file one unassigned issue, `Map audit stopped`, and nothing runs while it is open; no audit ended ok for the set days files one more, which does not stop the audit. A run that found no free pod or was refused costs nothing and leaves the period free. GitHub and the tracker are read at most every ten minutes. The job leaves its answer in `map-audit/job.json` of the job folder (a name a check may no longer take).

A project's `[daemon.audit]` table may turn on `land = true` with an `author` (the login that opens audit pull requests): the daemon then lands a recorded audit's pull request with no owner approval, inside limits it checks itself. The pull request must be the branch, number and first commit of a finished `ok` record of its own audit schedule (it waits while a run has not ended); each later commit must be an update merge whose second parent is on the target and whose tree equals the daemon's own trial merge of the two parents; the changed files are nothing, the audited card, or that card with one new card and the index, and never a protected card of the audit settings file. The newest `landing/tests` must have passed on the head and the branch must be up to date, both read again right before a merge commit that names the head. The owner's change request makes it wait; red tests, a broken limit or a refused merge are said once and told to the audit task, which closes and replaces the pull request. An audit's pull request is taken after every approved one and before any unapproved pull request's speculative test; a pass on an older target is tested again on the current one before the merge; a network or server error on the merge or the trial merge is tried again, not said as a refusal. The audit's branch prefix must make `wip/<plan>` branches (the only shape the queue takes), or `land = true` is refused at start; only pull requests into the target from the audit's author count as its own. A pull request closed for not landing counts as a failed run (in a row with the next, though each was opened ok), and its record is written again if the log store was out; a reason of an older head does not close a pushed-again pull request. With no record at all, the days with no good audit count from the first look. `land = true` is refused at load without an `author` or with no protected cards in the audit settings file; with `land` off every pull request needs the owner's approval, as before. A `Card-invariants-judged:` line now turns a pull request back as a `Card-reviewed:` line does, except on a recorded audit. An audit pull request that has no record of its run and is a day old or more is replaced like one that cannot land, unless the owner approved it or asked changes. With `land` off, a recorded audit's pull request may carry the `Card-reviewed:` and `Card-invariants-judged:` lines and lands by the owner's approval.

## 0.4.5

An internal package it imports moved (the release download shared by `dev-pod` and `review`). No change in what it does.

## 0.4.4

The review package the landing runs knows the review file's new `harness` key and reads OpenCode's stream; a review file without the key behaves as before.

## 0.4.3

No change in what it does: the schedule's record reading (`ReadRecords`, `StartedDay`, `Counts` and the result names) is exported, so the CI box's `status` reads the sweeps' records the same way.

## 0.4.2

`[landing] deploy_key` and `deploy_key_proof` are taken when absolute on the host that lands or on the machine reading them, so `landing watch` on Windows works for a project that lands on Linux (`/srv/...` paths). A relative path is still refused on every platform.

## 0.4.1

`landing daemon run`: a project whose check at start fails (a GitHub call that fails) is tried again, after 30 seconds, then twice the last wait, up to 30 minutes, and each failure is said with its next wait. A wrong landing bot login, or a project that cannot be built from its settings, still ends that project at once. When no project and no review desk could start, the daemon still ends with 1 for the service manager.

## 0.4.0

`landing daemon` can run a project's timed jobs: `[[project.schedule]]` tables (name, kind, days; 0 is off; none means nothing runs) in the daemon file start a job of the job service once in each period, keep their records in the log store (`sweeps/<name>/<run id>.json`, `sweep-days/<name>/<day>.json`) and take a run up again after a restart. A schedule needs the file's `[logstore]`. `landing daemon check` prints each schedule with its last run and next due day, and refuses a project whose job commands write the log store at another place than its `log_prefix`.
The daemon turns a pull request back whose commits carry a `Card-reviewed:` line.
`landing test` and `landing suite` take `--log-prefix` (default `.`, today's paths): the project's place in the log store, where `jobs/<run id>.json` and `scheduled/<run id>/job.json` are written.
`landing daemon` runs a project's scheduled full suite: a `[[project.schedule]]` table with `task = "suite"` (one for each project) starts the job kind that runs `landing suite` once a day, from the UTC hour of the project's `[daemon.suite]` table (`hour`, `priority`, and `labels`, which may be none) in its `factory.toml`, only when the target branch moved since the last verdict. The day's attempt is `scheduled/attempts/<day>.json` in the project's place in the log store; the run's answer counts only when it started after the job did. A `suite_red` verdict files one issue (a comment on the open one, else a new one in Backlog related to the plans landed since the last green run), titled `Scheduled full suite red: <target> at <short head>`; the filing is kept in `scheduled/<run id>/filing.json` and tried again from it, never by a new run. A red static check or time gate is recorded and not filed. The daemon needs the project's `[quality]` table for the known-flaky list (read as the tested commit has it, as of the day the run was judged) and the Linear login in its environment.
A project's own scheduled check is a command in its `factory.toml`: `[[daemon.check]]` tables (`name`, `command`, `labels`, `priority`) and a `[[project.schedule]]` with `task = "check:<name>"` (one for each check) run it as a job of the service, `landing scheduled-check NAME --dir DIR [--release DIR]`, which runs the command in the installed release and leaves its answer in `DIR/NAME/job.json`. The command prints one JSON object, `{"summary": "...", "finding": {"key": "...", "title": "...", "text": "..."}}`, with `finding` left out or null when it found nothing; any other output or exit status is a failed check. The record is `ok`, `gone` or `failed`; one issue is filed for each new set (its text ends with the line ``Set: `<key>` ``, which finds it again), none while the same set is open or was filed last, a cleared set is forgotten, and a filing that failed is tried again with the same set, not by a new check. The set filed last and the one waiting are `DIR/NAME-filed.json`. `landing daemon` refuses a check named like a folder its job folder uses (`full-suite`, `settling`, `sweep-records`, `landing`).
`landing daemon` answers the reviews sessions ask for (the job of its kind is `review answer`; the optional `[reviews.marks]` table, `NAME = "login"`, fills a `@NAME@` mark in a repository's review settings, and the `progress` command is run with the plan's slug as its last argument and prints the progress log's link on its first line): a `[reviews]` table in the daemon file (`kind`, `dir`, `progress`, and a `[[reviews.repo]]` with `name`, `config`, `template`, optionally `template_from`, `client_id` and `key_file` for each repository) starts one review desk for the daemon, beside the projects' loops. Each repository's own review settings on its default branch name the marker and the logins (the App's own login must be among them; the others are the sessions'); a repository whose settings cannot be read is said and passed over. The desk refuses a request that does not read, is for a head that is not the branch's present head, is on a fork or another branch, was already started or has a result, or was not started within 30 minutes; it posts `Review started` and reads it back before it asks the job service for the review kind, one review at a time, oldest request first, and answers `Review: not run` (naming the request) when a job ends with no answer or the service has no record of it. Any running job but a pull request test of the daemon's projects holds a review back; no started note is posted while an update holds the projects. The reason in a public comment is one of a fixed list: what the job service said goes to the daemon's log only. The daemon ends with 1 only when neither a project's loop nor the desk can run. `landing daemon check` lists each repository and refuses one that two daemons list, and a review job kind or folder used twice.

## 0.3.0

New `landing watch PR [--timeout MINUTES]`: the pull request watch. It prints one line about the test result of the head and exits 0 (landed), 1 (closed or not landed), 2 (still waiting) or 3 (stopped); on Linux it shows as `pr-watch` while it only waits. The `Tests passed on <commit>` status text has one definition shared by the test job's static-only retest and the daemon's decisions (`internal/landing/queue`, new). A project's `factory.toml` may now hold a `[daemon]` table (owner, accept label, comment markers, session bot); other commands ignore it. The `[daemon]` table also needs `head_result_marker`, the name of the hidden trailer that makes a result comment post once. The loop for one project (`internal/landing/daemon`: the test slot, merge settlement, landed-branch deletion, hooks that do nothing by default) is in the program, started by `landing daemon run`.
`landing daemon run --file FILE` runs one landing loop for each project of a daemon file (the daemon's folder, a job-service client, and for each project its checkout, folders, App, job kind and log store place); a project that cannot start or crashes stops or delays only itself, and the daemon ends with 1 only when none can run. `landing daemon check [--dir DIR]` reads every daemon file in the folder, prints which daemon serves which project and what each would do next, refuses a project listed twice and a shared folder, job kind or log store place, and writes nothing.
The daemon makes a project's releases. A project's `[daemon]` table may hold `[[daemon.release]]` lines (name, prefix, changes folder, changelog, `touched_by` pattern, `when` = `landing` or `request`; none is allowed): after a landing that brings in a change file of a `landing` line, the daemon makes the next version's changelog section, release commit and annotated tag and pushes the target branch and the tag together or not at all; a release refused is kept until its comment is posted, and GitHub's tags, never the note, decide whether a release exists. A `request` line is made when a `release-request` tag is on GitHub: the note on it goes to the log store (the daemon file's optional `[logstore]` table: `program`, `config`, `secrets`) before the tag is deleted. New `landing request-release LINE [--repo DIR]` makes the request (exit 0 requested, 1 not, 2 usage). The log store client gains `put`.
The daemon updates itself (`internal/landing/selfupdate`). A daemon file may hold an `[update]` table (all keys required: `program`, the start path, a copy the daemon's user can write; `setup`, the set-up command and its arguments; `tools`, the tools besides `landing` whose pinned programs must be in the cache). With it, every 10 minutes and at once after a release the daemon made, it looks first for a newer tag of a project's `landing` release line that contains the commit its release copy is at, then for a newer Factory package (`fomo-agents install` in each project's release copy). It starts only when the job service runs no job; when a newer tag was found and only this daemon's own tests run, its projects start nothing new until they end, and the job service is asked again once they are held. A newer package is known only by installing it, so that look holds the projects only for the install. The order: check the tag out, install, fill the cache for the new pins, run the new program's check for each project that runs now, run the set-up, replace the program and end with exit 75. A move cut short (the daemon stopped between the checkout and the swap) is undone at the next start from `updating-from.txt` in the daemon's folder and tried again. A refused package is not blamed on a project release: that release is put back unrecorded and tried again at the next look. Any failure leaves the old program; a failed project release is put back (set-up run again), written in `update-failed.txt` and `tools.json` and not tried again until a newer one comes; a failed package is written in `tools.json` (`package_failure`) the same way; a cache that is not filled is tried again at the next look. `tools.json` keeps its fields and gains `package` and `package_failure`. `landing daemon check` gains `--file FILE` and `--project OWNER/NAME` (that one project alone, as the update asks the new program) and a note for each project whose package range picks another release than its daemon's others.

The daemon was compared with the Python it replaces, on the same input: the choice, the reason, the status text and the whole comment of each pass, the settling of merges, and past releases made again in a throwaway repository. Five differences were fixed. The reasons a pull request is held back are said in the order they were met (the pull requests the queue refuses, in the order GitHub listed them, then the queue's own). The hidden marker of a result comment writes every character outside printable ASCII as `\uXXXX`, as the Python did, so readers of old comments read the new ones. The request file's `started` time has six digits of fraction, none for a whole second. A refusal's text from GitHub is cut at 300 characters, not 300 bytes. A release reads its changelog and change files as text, so a checkout with CRLF line endings makes the same release as one with LF.
`landing daemon run` and the update's check of one project read every daemon file of their file's folder and refuse what their own file shares with another (a project, a folder, a job kind, a log-store place, the daemon's own folder), as `landing daemon check` does. A project release that fails under a Factory package refused before is not recorded as failed: that pair of tag and package is not held for or installed again, a newer tag or another placed package is tried, and a release that passes under it clears the refusal. A move the daemon began and did not finish is undone at the next start; when it cannot be, `tools.json` keeps `updating_to` and the update retries it on every pass; a move that cannot be undone here (no note and a commit the copy lacks, or a project the file no longer has) is let go. A daemon file in the folder that does not load is named and left out of the comparison. The daemon's hold on new tests is set only between two starts of a loop. A release's commit, tag and merge are made by the landing bot (`[landing] bot_name` and `bot_email`), whatever git identity the clone or the machine has; without them no release is made and the error names the setting. With two `landing` release lines, a tag the first made still counts as the landing's release when a later line fails; the failure is said.

## 0.2.0

* New optional `[landing]` key `suite_workers`: the suite's worker count. With it, the pinned `pod-check` reads a pod with `reading --max-workers <suite_workers>`, so a host is judged on the CPUs the suite loads; without it (or 0) the reading loads every usable CPU, as before. A negative value is refused.
* A pod refused as busy is reported with its whole reading: host CPUs, load, free CPUs, workers and slowdown.

## 0.1.2

* The pinned `pod-check` download is checked by comparing the sum `sha256sum` prints with the pinned one, so the reading command works with the GNU and the macOS `sha256sum` (macOS has no `--status`). A wrong sum is still never kept or run.

## 0.1.1

* With no `reading_command`, a pod is read with the release's pinned `pod-check` (linux-amd64): the reading command fetches it to `/work/bin/pod-check` from the pinned suite's release, checks its sha-256, then runs `pod-check reading`. The pod image needs `curl` and `sha256sum`, not `pod-check`. A release whose package pins no `pod-check` stops the job before it rents.
* A pod dropped at its ready limit is named with the last read that failed on its own (for example `exit status 127`), not with the read the limit cut off (`i/o timeout`).

## 0.1.0

New suite tool: the job that tests a pull request before it merges, or the whole suite of a branch, on a pod it leases from the pool. `landing test --dir DIR --target BRANCH` is the daemon's job for the request in `DIR/landing.json` (the result goes to `DIR/<job id>.json`); `landing suite --dir DIR --target BRANCH` is the whole-suite run (its answer is `DIR/full-suite/job.json`); `landing run` is either by hand; `landing pod SPEC` is the command the lease runs on the pod it holds. Every project fact is the `[landing]` table of the installed release's `factory.toml`; the pool, pod key and log store come from options or `LANDING_*` variables (`landing --help`). A result counts only with the pod's exit status, the pinned commits and fitting figures; the last output line is `result: ` and the result document, which is also kept in ci-logs (`jobs/<run id>.json`, `scheduled/<run id>/job.json` for a suite). Exit status 0 counted, 1 stopped or not counted, 2 usage, 10-16 and 20 the pod's outcomes. `after_pass` runs after a counted test and only reports.
