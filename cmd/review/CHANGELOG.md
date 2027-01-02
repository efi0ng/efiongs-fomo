# review changelog

## 1.10.2

A test that runs pytest inside itself no longer hides the review's own failed tests: the failed tests and the failures' text are read up to the last short test summary of the output, not the first. Before, such a review could report 0 confirmed when every test had failed.

## 1.10.1

- No change to what this tool does: a package it shares with `landing` now also notes a full pass after a retest of the static checks alone.

## 1.10.0

`findings.json` takes an optional `left_out` list of the findings the reviewer did not report; it is in no count, headline or pull request comment, and another shape is noted in the result (`left_out_note`). The prompt templates have the reviewer weigh each finding by the findings guide, and a correctness finding needs proof.

## 1.9.0

- Every broker sign-in is with a key. A credentials file that holds only a password is refused, saying to run `ci-box computer set-up` on a computer.
- A computer signs in to its pods with its own `computer_ssh_key` beside the named key file.

## 1.8.0

- A broker credentials file may hold a key in place of a password.

## 1.7.1

- Built with the module's new requirements (age and terminal input, for `ci-box computer`); nothing in what it does changes.

## 1.7.0

- Signs in to the broker and the pods with this computer's own keys where it has them, else with the shared login and key.

## 1.6.4

Built with the pool's new `registry_id` of a repository's `image`. Nothing changes in what this tool does.

## 1.6.3

Built with the landing changes for releases that need a full pass; no change in behaviour.

## 1.6.2

* Built with the pool's new per-repository CPU pod size; nothing it does changes.

## 1.6.1

Nothing to do and no change in behaviour: it is built from the shared daemon code, which changed for the product box of a landing project.

## 1.6.0

A repository's review settings no longer choose which secrets `review answer` sends to a review's pod.

* The model key of a desk review comes from the secret the daemon file's `[[reviews.repo]]` names in the new key `model_key_secret`. A daemon file with no `model_key_secret` has no paid fallback: its reviews run on the subscription only, and one asked for while the subscription cannot be used is answered "not run".
* The deploy key of a desk review comes from the repository's `deploy_key_file`, or the `--deploy-key-file` given to `answer`. `model_key_env` and `deploy_key_env` of the settings are not read by the desk.
* A repository whose settings give no `[model_login]` subject is answered "not run", and nothing is leased.
* `review run` takes `--model-key-secret NAME` (also empty) to choose the keys the same way, and then refuses a config with no `[model_login]` subject, so the paid key is only the subscription's fallback. Without the flag, `run` and `session` read their keys as before.

A review's record always goes to one fixed folder, so no folder name in a repository's settings chooses where a desk review writes, or stops a review.

* `review answer` writes a run's record to `<dir>/tmp/review/records` and uploads it to `ci-logs/catching/<run id>/`. It ignores `record_dir`, `git.record_ref`, `git.record_folder` and `[store] prefix`; a repository that asks for a records branch gets none from the desk.
* `review ask` and `ask --fetch` read `ci-logs/catching/<run id>/`, and no longer refuse a config with `git.record_ref`: they keep their copy in `tmp/review/_records`.
* `record_dir` is optional: with none and no `git.record_ref`, a record goes to `tmp/review/_records` below the folder `review` runs in. `[store] prefix` is optional and ignored.

A relative `dir` of the daemon file's `[reviews]` is made absolute, so the review's child finds its settings and prompts.

* A file in a pod's record whose name leaves the record's folder (`../..`, an absolute path, a backslash or a drive letter) is left out, so a repository's commands cannot write elsewhere on the machine that keeps the record.
* Keys are removed from the names of a record's files too.
* A `[store]` holding only the ignored `prefix` no longer asks for the four variable names.

## 1.5.1

No change in what this tool does: it is built with the product box code, which gained the job that starts a box's self-update.

## 1.5.0

Also reads `settings.<identity>.env` from the Factory's secrets folder, after `secrets.<identity>.env` and winning over it; nothing needs to move; an App whose client id is not the one the identity's own files name is now refused; on Windows, a name in the checkout's `.env` and two spellings of a name in one file now match in any case; a repository asked for by the name it had before a move or rename is now refused.

No change in behaviour: the map caretaker settings package this tool is built with takes a new optional key.

A session's secret files are deleted from its pod before the pod is released for another lease, however the run ended; a pod whose files cannot be deleted is removed instead.

## 1.4.5

No change in what it does: the shared GitHub package gained a read of workflow runs for `plan runs`.

## 1.4.4

The placing code it shares lets OpenCode's read-only agents run `map-check lookup` by `.fomo-bin/fomo.exe` too.

## 1.4.3

Rebuilt with the Linear client whose open filter leaves out Duplicate issues. Nothing else changes in this tool.

## 1.4.2

A relative `SETTINGS_FILE` or `SECRETS_FILES` path written in a checkout's `.env` is now read from that checkout's folder, not from the folder the command runs in. Absolute paths and paths set in the environment are as before.

## 1.4.1

Rebuilt: a package it imports changed (OpenCode's read-only agents may run `.fomo-bin/fomo map-check lookup` in place of the package's `tools.py`).

## 1.4.0

* Reads a box file or pool file that has repository tables (`[[pods.repository]]`, `[[repository]]`). An older release refuses such a file.
* `review run` and `review session` name the repository of `repo_url` to the pool, and say when the pod has the pool's default image.
* A run whose settings keep the pod's OpenCode when the wanted one cannot be installed says so in its one line and in the cost comment.

## 1.3.0

`review answer --daemon-file` refuses a daemon file with a project that names no `box`, or with an `[update]` table that names no `release`, as the landing daemon now does. The file a central Droplet's set-up writes has both.

## 1.2.2

The usage text of `run` and `session` names `--asked-by session|daemon|schedule`, `--asked-for`, `--pool-login`, `--settings-from` and `--deploy-key-file`, which it left out.

## 1.2.1

Rebuilt with the shared broker-config code; no change in behaviour.

## 1.2.0

`review answer` reads a daemon file whose `[update]` table names the Factory's release folder (`release`), or whose project of a product box has `periods`.

`review answer` takes a repository's own deploy key from the daemon file's `[[reviews.repo]]` (`deploy_key_file` with `ssh_command`): its checkout and its review use that key and no other repository's.

The marks `@DEV_BOT@` and `@DEV_EMAIL@` in a repository's review settings are filled from its own `factory.toml` (`dev_bot`, `dev_bot_id`, default branch) where the daemon file has no value. A repository whose settings keep one of the daemon's marks unfilled is now refused by name, not read with the mark as a login.

## 1.1.3

Rebuilt with the shared landing code, which no longer reads soak runs; no change in behaviour.

## 1.1.2

The paid review installs and checks OpenCode 2.6.7 (was 2.4.5); its model stays `gpt-6.2-sol`.

## 1.1.1

A `[landing]` table that still has `release_tags` is refused by name, like any unknown key.

## 1.1.0

No change in what it does: it imports packages that gained the Factory host file's place and reader (`machinedir.HostFiles`, `agentconf.ReadHost`).

The review's pod is made a Factory host, as root, before the project's setup: the machine-wide host file takes the Factory's range, or, with `--host-package TAG` (which `review answer` hands on from the daemon's own release), that release; the flag takes one exact version (`1.2.3` or `v1.2.3`) on `review run` and `review session`, and a range is refused with exit 2.

## 1.0.1

The shared identity check moved into the secrets package; no change in behaviour.

## 1.0.0

A review file needs `harness = "opencode"`. A file with no `harness` key, or with `harness = "pi"`, is refused before a pod is leased, and the message names `harness = "opencode"`. PI's reader is gone: the key used to default to PI. A result with no harness is named OpenCode on the pull request. To move: add `harness = "opencode"` to each `review.toml` and move the `commands.run` of the review to OpenCode before updating the tool.

## 0.16.1

No change in what it does: it imports a package whose settings reader no longer takes the optional program and map_check keys of [daemon.audit].

## 0.16.0

The built-in price list (read 2026-12-23) adds claude-opus-5-6, claude-sonnet-5-6 and gpt-6.3-astra, and gives the OpenAI models their cache-write and long-prompt rates: an OpenCode step with cache writes and no cost is priced at the 30-minute cache-write rate, no longer at the input price, and a step over 272,000 input tokens at the long rates.

## 0.15.0

The default folders are the Factory's own, under one machine folder (`efiongs-fomo` in the local app data folder on Windows, in the user config folder elsewhere); an older folder is used while it exists and the new one does not. Downloaded programs start afresh in the Factory's cache folder. `AFT_CACHE` and every path setting still win.

## 0.14.0

`review` takes the commit author from the top-level `dev_bot` and `dev_bot_id` of the default branch's `factory.toml`, and the counted logins (with a `[github] marker` and no `logins`) from `dev_bot` and the new top-level `landing_bot`, when its own settings leave them out; settings that give them keep working. The branch's own `factory.toml` never changes them. `run`, `session` and `ask` read `origin/<base_branch>:factory.toml` of the config's repository, or the file `--factory-file` names; the review desk gives its job the default branch's file.

The quality package this tool imports gained the timing-log commands. What this tool does has not changed.

## 0.13.3

Starts its programs through the Factory's command starter, so a program started by one with no console window opens none. Nothing else changes.

## 0.13.2

Rebuilt with the landing daemon package, which now carries a project's notes (printed by `landing daemon check`, said by the daemon at start); nothing changes in `review`'s own behaviour.

## 0.13.1

The suite's shared dependency list changed (the Monitor's window libraries were added), which gives every tool a new version number. What this tool does has not changed.

## 0.13.0

`review session` takes an optional second pass (OpenCode only): `commands.second_prompt` prints the second pass's prompt after a first pass that ended well, with `limits.second_seconds`. Both passes spend from one model cap. The after command still runs when the second pass fails or is cut, and reads each pass's final message from `$REVIEW_FIRST_FINAL` and `$REVIEW_SECOND_FINAL` and how it ended from `$REVIEW_SECOND_END`. Settings without the key behave as before; an older `review` refuses the new keys, so move the pin first.

## 0.12.0

For an OpenCode pass `review` now reads what the pass spent from OpenCode's own database on the pod, whole and subagents included. It downloads `model-use` for linux-amd64 from the release it was built from (checked against the release's manifest) before it asks for a pod, and puts it on a linux-amd64 pod; `--pod-tools DIR` takes `DIR/model-use` instead, for a build not yet released. Each pass gets a private folder under `keys/` named to the project's `commands.run` in `REVIEW_PASS_DIR`; a run that keeps OpenCode's data in `$REVIEW_PASS_DIR/data/opencode` has its spend read while the pass runs and once more after it has ended, and the folder is deleted after that reading. The readings are in the result's and the record's `model_spend.reads`, by pass (`final`: read after the pass ended). A pass with no reading (no `model-use` to place, another kind of pod, a failed command, a run that ignores the folder, a job stopped from outside) has no entry, never a spend of $0, and the review runs on.

An OpenCode review may start subagents, and what they spend counts. A pass's spend is now the larger of its latest whole reading of OpenCode's database and the steps its stream prints; passes add up, a reading replaces only its own pass's earlier one, and the cap stops a pass when the sum is over it (a step under way, or one the reader has not yet seen, may pass it). A pass is no longer stopped because its spend cannot be read or priced (an unreadable `step_finish` line, a model with no price, a pass that ends with no step), and a review is no longer not run for it: the time limits and the pod cap hold it. The result's `model_spend` loses `no_cap` and `no_cap_pass` and gains `known` (absent when all was read; `part`, `no_last` or `unknown`), and the pull request's comment says "The model's spend is not known in full: only the main session was counted", "...: the last reading is missing" or "The model's spend is not known: only the time limits applied"; a run cut at the cap says that instead. On release the lease's `ran` carries `spend_not_known` and up to five fixed `issues` lines (spend not known, cut at the model cap, stopped at the pod cap, record not kept, started but did not run).

A project's `commands.run` for OpenCode should now keep OpenCode's data in `$REVIEW_PASS_DIR/data` (`XDG_DATA_HOME="$REVIEW_PASS_DIR/data"`, folder and config made there, mode 700) and drop its `"task":"deny"` permission; the title stays fixed (naming a session is a paid call nobody needs). Until it does, a review whose `run` ignores the folder has no reading, so its spend is reported as not known in full (only the main session was counted), and its subagents, if still denied, spend nothing. The Factory's own `review.toml` does both and falls back to its old behaviour when run by an older `review`.

## 0.11.0

New optional review-file key `harness`: `"pi"` (the default, so a file without the key runs and reports as before) or `"opencode"`, which reads OpenCode's `step_finish` events. The name goes in the result (`harness`), the lease's record and the cost marker. With OpenCode the spend is priced from the Factory's own price list when OpenCode reports a cost of 0, and a pass whose spend cannot be counted (an unreadable step, a model with no price, no step read at exit 0) is stopped with the reason in the result and the pull request's comment. The model cap is checked after each reported step; what a session summary costs is not counted. The lease's record `ran.harness` now carries the harness's name (it was the version line; the version stays in the result). The run now removes the pod's `keys` folder (the model login and deploy key) when its stages end, for PI repositories too, and OpenCode's private login folder is made under it. The ChatGPT plan's limit is read from an `error` event of type `provider.chatgpt-limit`. An older `review` refuses the key as unknown, so move the pin before adding it.

To move a project's reviews to OpenCode: update the tools first, then set `harness = "opencode"`, `install`, `check`, `run` and `report` in its review file (the Factory's own `review.toml` is the model). `install` puts OpenCode at the version in the Factory's `internal/devpod/pins/pins.toml`, `check` fails on any other version, and `run` is `opencode run --format json --auto --standalone --model "openai/$REVIEW_MODEL#medium"` with a fixed `--title`, the project's settings, Claude Code's files and the self-update turned off and subagents denied (`cmd/review/README.md`). Until the new `review` is installed, an older one refuses the file with `unknown key harness`, spends nothing, and the plan challenger stands in.

## 0.10.2

Built with the landing settings' new path rule: no change to what `review` does.

## 0.10.1

Built with the landing daemon's new start: no change to what `review` does.

## 0.10.0

`review answer --daemon-file FILE [--settings-from CHECKOUT] [--pool-login DIR] [--deploy-key-file FILE]` is the review job of the landing daemon's review desk: it finds the oldest request that was started and has no answer, checks it again, builds the review's prompts from the repository's default branch, the plan's Linear issue and the project's progress command, runs `review run` once for the head, posts the cost comment (or `Review: not run` with a reason from a fixed list), and uploads the record to the log store. It is described in the README ("answer"). It needs the daemon file's `[reviews]` table, which may name `@NAME@` marks to fill in a repository's review settings.
`review run` says `Review: not run: ` and a fixed opening of the tool's reason (`the harness failed (exit N)`, `the model spend cap ($N)`) in its comment, else `the reason is in the record`, where it said `see the result file on the machine that ran it`.
`review ask` reads a "not run" answer that names a request (a `request` field with the request comment's id) as the answer to that request only, and one that names none, as before, as the answer to every request of the head. The comments `ask` posts and the texts it reads are unchanged.

## 0.9.7

The GitHub client's calls gained a per-call time limit, conditional reads and the daemon's pull request, status, comment and atomic-push calls; no change to what this tool does. Its pull request comment reads now send the kept ETag.

## 0.9.6

* A leased pod refused as busy is reported with its whole reading: host CPUs, load, free CPUs, workers and slowdown.

## 0.9.5

* A leased pod dropped at its ready limit is named with the last read that failed on its own, not with the read the limit cut off (`i/o timeout`).

## 0.9.4

Built with the GitHub App package, which gained a read-only call for a commit's statuses (the landing tool's); nothing changes in this tool.

## 0.9.3

The pool's answers may carry the new optional fields `card`, `running_since` and `provider` (landing leases); this tool sends no landing request and behaves as before. A pool request that finds no allowed card on offer now answers `no pod` naming no provider.

## 0.9.2

The SSH client asks for the pinned host key's algorithm, so a server that holds several host keys (a Windows OpenSSH service holds three) is no longer refused as "changed"; a caller that takes no output no longer panics.

## 0.9.1

Rebuilt with the shared pod `Record` that gained an optional `usage` field; no change in behaviour.

## 0.9.0

`review ask --config F --pr N --plan P --head SHA --result FILE` asks the answering service for a pull request's review, for a machine with no pool login (a dev pod), and keeps the result and record as a local run does. The config gains an optional `[store]` table (the names of the variables holding the bucket's endpoint, name and read key, and the records' folder) that `ask` needs, and `[github]` now also names the exchange's markers (`<marker>-request`, `-started`, `-notrun`). `review ask --config F --fetch RUN_ID --result FILE` reads a run's record again. `run --pr` also refuses (exit 3) a head the service has marked started. A cost marker now also says whether the run ran (`"ran"`). The format, the waits (30 minutes to start, 90 to answer) and the exit statuses are in the README.

`review run` and `review session` now decide that the ChatGPT plan's limit was reached only from an error event of the model's stream (`error` or `response.failed` with the code `subscription_sharing_usage_limit_exceeded`), not from the code appearing in any text the model was shown. `run` also refuses (exit 3, before any lease) a config that has no `[model_login]` table where the same file on `origin/<base_branch>` has one, so a branch cannot move its own run onto the paid key. `run --pr` no longer posts a cost marker when the run was refused before any lease.

`review run` and `review session` can take the model from the owner's ChatGPT subscription instead of a paid key. A config with a `[model_login]` table (`subject = "models.login"`) asks the owner's Monitor for the login over the broker before any lease and again before each model pass, proves the token with one tiny OpenAI answer, and uses the subscription; the paid key (`model_key_env`) is used only when the subscription is unavailable, the Monitor's paid-key switch is on and the key is held. Any other answer is `review: not run (<reason>)`, exit 3, nothing leased; a run never moves to the paid key midway. With no answer, the switch value last received on this machine counts (kept in the user's cache folder; never received counts as off). The token reaches PI as `auth.json` under `openai`; the commands read the route in `REVIEW_MODEL_ROUTE`. The result names `model_route`, and the lease's `ran` record and the cost marker name the route: a subscription run's marker holds the pod's cost only. A subscription run needs no paid key in the environment. An older `review` refuses the new table as an unknown key; a config without it is unchanged. The request, the answer and the rules are in the README.

`review run --pr N` guards and marks a pull request's review. The config gains an optional `[github]` table: `logins` (the GitHub logins whose comments count: the App that posts the marker and any other that may have paid for the head) and `marker` (the hidden marker's name, `<!-- <marker>: {json} -->`). With `--pr N` (the repository is `origin`'s, the App is the settings checkout's, `--settings-from`), `run` refuses before any lease (exit 3) when a comment on the PR by one of those logins ends with the marker for this head, or when the PR's comments cannot be read; and a run that leased a pod (it ran, or failed after leasing) posts one comment: the headline, the cost and counts, and the marker (`run_id`, `head`, `cost_usd`, `model_usd`, `harness`, `model` and the counts). A failed post is said on stderr and does not change the exit status. `--pr` without `[github]` is a usage error. The comment holds no prompt, plan text, finding text, path or link.

`review` runs from a committed config that holds no machine path and no key. A `git.repo_url` that starts with `https://` (a public repository) is cloned with no deploy key: `deploy_key_env` may be left out, no key file goes up and git gets no ssh command; an ssh URL still needs the key. The pool login comes from a folder, `--pool-login DIR` (default `POD_POOL_LOGIN`), holding `pod-pool.toml` (`[broker] url`), `agent.json` and `agent_ssh_key`; the config then leaves out `[pool]` and `ssh_key_file` (giving both is an error), and a missing file is refused, named, before any lease. The model key, and an ssh config's deploy key, are read from the environment, else from the secrets files the settings checkout's `.env` names (`--settings-from CHECKOUT`, else the working repository), the deploy key else from `--deploy-key-file`. `run` now refuses before any lease (exit 3) a head that `origin`'s branch is not at, and caps (`model_cap_usd`, `pod_cap_usd`, `limits.harness_seconds`) above the config file's own on `origin/<base_branch>`. A relative `record_dir` resolves against the working folder. `review needed --count-deleted` counts deleted code lines too, so a branch that only deletes code still needs a review. A config that gave a deploy key for an https URL keeps working but the key is no longer used for the clone.

## 0.8.2

The shared broker configuration package gained the subject cistore.job.*.progress for cistore serve; nothing changes here.

## 0.8.1

The Go module path is now github.com/efi0ng/efiongs-fomo and --version reports the suite as (efiongs-fomo <suite>), after the repository rename.

## 0.8.0

`review run` and `review session` take `--asked-by` (`session`, `daemon` or `schedule`) and `--asked-for` (an issue or pull request), and send them with the machine's host name as the pod request's `origin`. When they release their lease, also after a failed or stopped run, they send `ran` (result, harness, model, model cost) and the `--trial` mark for the pod's record. Needs a `pod-pool` that keeps pod records (the fields are optional on the protocol).

## 0.7.11

No change in what it does: it is rebuilt because the needs-you service package it includes changed (a dismissal of a question whose source is out of reach clears it at once).

## 0.7.10

No change in what it does: it is rebuilt because the needs-you service package it includes changed (a question line carries an `asked` field).

## 0.7.9

No change in what it does: it is rebuilt because the needs-you service package it includes changed (a question is named by a key, not its title; protocol version 2).

## 0.7.8

No change in what it does: it is rebuilt because the needs-you service package it includes changed (an answer whose question went is kept and shown as not delivered).

## 0.7.7

Nothing changes for this tool: it shares the broker config package, which now also makes the needs-you service's login and the owner's computers' login.

## 0.7.6

No change of behaviour: rebuilt with the broker config of `internal/brokerconf`, which now also lets the monitor login call `cistore.reports`.

## 0.7.5

Nothing changes for this tool: the pool request rounds, the SSH pod wrapper, the work-user switch and the interrupt handling now live in packages that `dev-pod` shares.

## 0.7.4

No change in behaviour: the pool package it shares with `pod-pool` gained dev pods and CPU pods.

## 0.7.3

Nothing changes for this tool: it shares the pod pool package, which changed for pod-pool.

## 0.7.2

No behaviour change of its own: it imports the job service package, whose `stop` now also stops a job left running by an earlier run of the service.

## 0.7.1

Fix: with `refuse_if_full = true` every "no pod" was final, including the timed-out round of a pool that has room and is still renting a pod, so a caller got exit 3 from an empty pool while the pool went on renting a pod nobody took. Now only a "no pod" the pool marks `full` is final at once; any other is asked again in 60 s rounds until `wait_minutes`, as without the setting. Needs a `pod-pool` that sets `full` (the release with this one): against an older pool the setting changes nothing, and the rounds run to `wait_minutes`.

## 0.7.0

New optional config key `refuse_if_full` (default false): the request carries `refuse_if_full`, and a "no pod" answer is final at once (exit 3, "no pod" said, nothing leased) instead of the 60 s rounds until `wait_minutes`. Without the key nothing changes. It needs a `pod-pool` that knows the field; an older pool ignores it and the request waits its 60 s round.

## 0.6.0

New `review session --config F --plan P --branch B --head SHA --prompt FILE --result FILE [--heartbeat FILE] [--trial] [--after-arg ARG]...`: leases a pod, clones the branch, runs `setup`, `install` and `check`, runs one headless pass (`commands.run`, the prompt on stdin) as `work_user`, and then, only if the pass ended on its own within `model_cap_usd` and `limits.harness_seconds`, the project's `commands.after` as `work_user` in the clone the pass left (`limits.after_seconds`). No writer, tests or triage. The result has a `session` object (`pass_exit`, `after_ran`, `after_exit`, `after_output`) and the usual cost; the record has `session.out` and `after.out`. A pass stopped by a cap or a limit runs no `after`, and `not_run` says which.

New toml keys, read by `review session` and ignored by `review run`: `commands.after`, `limits.after_seconds` and `[[secret_files]]` tables (`env`: a variable on the caller, `file`: an absolute path on the pod). Each secret file is uploaded like the model key, handed to `work_user` and scrubbed from the record, the result and the output. A session file needs no `commands.report`, `[[tests]]` or test and triage limits. `review rate` leaves sessions out of its totals. See the README, "session".

## 0.5.0

`review run` gains `--heartbeat FILE`: a JSON file replaced once a minute and at each stage change (stage, last activity, the pod's name and price, the pod's and the model's spend so far, the outcome; never the lease id, an address or a key). New optional config key `inactive_minutes`: a pod whose stage command prints nothing for that long, with no stage change, stops the job ("no activity for N minutes in <stage>") and is released for removal; it must be longer than every `[limits]` value, and an older file without it loads as before. After any stop (inactivity, pod cap, interrupt) the lease is released within a minute even when a command on the pod never returns, before the record is published. The pool request goes in rounds of 60 s (90 s deadline each) until `wait_minutes` is used up; only the pool's own "no pod" reply exits 3 (nothing leased): a request that ends any other way (deadline, interrupt, signal, lost connection) now exits 1 and writes no result, because the pool may already have granted a pod. SIGTERM and SIGHUP end the run like an interrupt; SIGPIPE is ignored (where it exists). Needs a `pod-pool` that knows `remove` for the removal; an older pool ignores it and idles the pod.

## 0.4.2

The shape `review` appends to the prompt asks for a `how` on every evidence claim again. For a claim that is shown, `how` is a reference to what shows it (a test id or a command and its result, or a path and line), one line and no reasoning; for a claim not shown it is one sentence on what is missing. The README says `findings.json` is the audit record, and that reports for people show the counts and the claims not shown. The keys and the form of a title and a point do not change; a file without `how` still parses and counts alike.
The reviewer's push-back `point` now starts with a summary line (a few words naming the claim, standing alone, not softening it), then the claim, `Cost if left:` and `Change:`; reports for people copy that summary. The keys and parsing do not change.

## 0.4.1

The shape `review` appends to the prompt asks for `how` only on an evidence claim that is not shown (a shown claim is `{claim, shown: true}`), and gives the form of a correctness `title` and a push-back `point`: one claim, evidence as references with their result, nothing about how the reviewer worked. The keys do not change; `findings.json` with or without `how` parses and counts alike, so an older prompt still works.

## 0.4.0

No change in what `review` does. It is rebuilt because the broker-config package it uses for the pool login now also writes the logins and callout key of cistore's job broker.

With no `git.record_ref`, `review` writes a run's record to a local folder (`record_dir`, as `<record_dir>/<run id>/`, the layout a push puts under `<record_folder>/<run id>/`) and pushes nothing. `record_ref` with `record_folder` still pushes as before; giving both forms is an error. `record_dir` is a new key: an older `review` refuses it ("unknown key"), so move the pin before adding it.

## 0.3.0

`review` takes its tests as a list: `[[tests]]` entries `{dir, command, format}`, format `pytest` (as before) or `gotest` (reads `go test -json`: failures by package and test name with their output, a build error as its package). The writer is told every folder and its format; the triage is fed failures of both kinds with the same verdicts schema. A file with `catch_dir` and `commands.test` still works as one pytest entry; giving both forms is refused. An older `review` refuses `[[tests]]` ("unknown key"), so move the pin before adding it.

## 0.2.1

The pod start script it shares with pod-pool runs apt-get only for what the image lacks (sshd, curl). No change to a review file.

## 0.2.0

`review` takes an optional `work_user`: the pod user that runs both harness passes, `report`, `test`, the triage fingerprint (`git status` in the clone) and the packing of the record; `setup`, `install` and `check` stay root. A review file without it behaves as before. An older `review` refuses a file that has it ("unknown key"), so move the pin before adding it.

## 0.1.0

First release: `review` runs a code review of a branch on a pod leased from `pod-pool`. `review run --config F --plan P --branch B --head SHA --prompt FILE --triage-prompt FILE --result FILE` requests a lease, renews it while it runs, clones the branch head into a folder of its own, runs the project's setup and a headless harness that reads the diff against the base and writes findings (evidence against the plan, correctness findings each with a catching test, push-back), runs the tests, has a second pass judge each failure (code bug or wrong test), scrubs the keys from the record, pushes it to a branch of the project's repository and releases the lease on every path. A correctness finding is confirmed only when its test failed and was judged a code bug. The model's spend is capped (the pass is stopped past the cap) and so is the lease's pod cost; the result JSON carries the counts by kind and verdict and both costs. A head whose result file exists is refused before a lease is requested. `review needed` says whether a branch adds enough code lines to be reviewed; `review rate` totals the records per plan. The model key and the repository's deploy key reach the pod only as uploaded files. Every command, limit and name comes from the project's config file (the README lists it); the file holds no key.
