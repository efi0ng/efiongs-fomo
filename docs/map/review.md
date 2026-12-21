---
paths:
  - cmd/review
  - internal/review
  - internal/modellogin
  - review.toml
  - docs/review-run.md
  - catch
---
# review

## What it is
A code review of a branch on a leased pod, with the project's own commands for the coding agent. One program, `cmd/review`; its config (`--config`, TOML) holds every limit, requires all of them and refuses unknown keys. Full flags, config and the result file: `cmd/review/README.md`; prompt templates to start from: `cmd/review/prompts.md`. The Factory runs it on its own branches: settings `review.toml` at the root, recipe and prompt templates `docs/review-run.md` (nothing in either names another project), through the launcher `<starting checkout>/.fomo-bin/fomo review ...`.

* `run`: leases a pod ([pod-pool](pod-pool.md)), uploads the keys as files, clones the branch, runs `setup`, `install`, `check`, then the harness on the review prompt. It then runs each `[[tests]]` entry, a second harness pass that judges each failing test (code bug or wrong test), brings the record back, scrubs it, keeps it and releases the lease (`internal/review/run`).
* The model login (`internal/modellogin`, optional `[model_login]` table; both Factory `review.toml` files have it): `run` and `session` ask the owner's Monitor for the ChatGPT login over the broker (subject `models.login`) before any lease and, on the subscription route only, again before each model pass, check the token with one tiny OpenAI answer, and choose the route once: the subscription, or the paid key only when the subscription is unavailable (no token, a 401, the plan's limit), the Monitor's paid-key switch is on and the key is held; any other answer is `review: not run (<reason>)`, exit 3, nothing leased. With no answer the last switch value received on this machine (a file in the user's cache folder, no token) counts; never received is off. The token goes to the pod as the mode-600 model key file, and the project's `run` command hands it to the harness (PI: `auth.json` under `openai`; OpenCode: `auth import` into a private per-pass folder); `REVIEW_MODEL_ROUTE` names the route; the result's `model_route`, the lease's `ran.route` and the cost marker name it, and a subscription run's marker counts the pod only.
* `ask`: `run` for a machine with no pool login (a dev pod): it posts a request on the pull request, waits for the answering service's "started" and result comments and reads the record from the CI bucket. `ask --fetch RUN_ID` reads a record again.
* `answer --daemon-file FILE`: the answering side of `ask`, the job of the landing daemon's review desk ([landing daemon](landing-daemon.md)). It takes the oldest started request with no answer, checks it again, builds both prompts from the repository's default branch, the plan's Linear issue and the progress command, runs the same `run` code once as a child, posts the cost comment (or a `Review: not run` with a reason from a fixed list), uploads the record to `catching/<run id>/` in the log store and removes secrets and the progress link from everything said or kept. A claim file for the head stops a second run (`internal/review/answer`). The comment texts and markers are `internal/review/prmarker`, which keeps the text a session reads; the `-notrun` marker carries `request` (the request comment's id), and `ask` reads one that names a request as the answer to that request only.
* `session`: the same lease, limits, scrub and result with one headless pass that may edit the clone, then the project's `commands.after` once on what it left. With `commands.second_prompt` (OpenCode only, refused at load otherwise) it runs a second pass after the first, with its own `limits.second_seconds`, under the same model cap. The prompt command and `after` read `REVIEW_FIRST_FINAL` and `REVIEW_SECOND_FINAL` (the passes' final messages, in `session.final.md` and `second.final.md`, absent when none) and `REVIEW_SECOND_END` (`ended`, `skipped`, `failed`, `timeout`, `cap` or `limit`; empty for the prompt command).
* The `harness` key (`pi` when left out, or `opencode`; an empty value is refused) picks the reader of the harness's output and the name the result, the lease record and the cost marker carry (`internal/review/harness`, `config`).
* `needed`: `yes N` or `no N`: whether the branch adds at least `--min-lines` lines of code outside `--exclude` (`internal/review/needed`); with `--count-deleted`, deleted lines count too, so a branch that only deletes code needs a review. The recipe's test for "a branch that changes any code" is `--min-lines 1 --count-deleted` with the prose paths excluded.
* `rate`: summarises a folder of records: findings by kind, confirmed code bugs, the wrong-test rate (`internal/review/rate`).
* Parts of the run: `findings` (the harness's `findings.json`; a correctness finding is confirmed only when its test failed and was judged a code bug), `triage`, `testrun` with `pytest` and `gotest` (output readers for the two test formats), `harness` (the model's usage and spend, the plan's limit and a failure's reason read from its JSON event stream by the reader the key picks; steps priced by `internal/prices`; an OpenCode pass's database read by `model-use pass` on the pod, [model-use](model-use.md)), `scrub` (removes secrets' text from everything kept), `publish` (pushes a record to a branch with git), `result` (the result JSON and record layout), `config`.

## Runs on
The caller's machine (any OS; `git` and `ssh` on the path for pushing a record); the review itself runs on the leased pod, whose image must hold `git` and an ssh client.

## Used by
A project's review job and its quick checks (`needed`, `rate`), run from a session or the daemon.

## Touches
The pool's broker (requests, renews and releases a lease), the pod over SSH ([pod-pool](pod-pool.md) `podssh`), the project's repository (a deploy key for an ssh URL, none for https), the pull request's comments through the App (`run --pr`, `ask`), the CI bucket (`ask` reads), and a record folder or records branch. With `[model_login]`, the Monitor (over the broker) and OpenAI's Responses endpoint (the one tiny check). `internal/review/scrub` is also used by `internal/devpod` ([dev-pod](dev-pod.md)).

## Gotchas
* The request goes in rounds (`internal/pool/rounds`). Only the pool's own final "no pod" is exit 3 with nothing leased; any other end of a request (a round's deadline, an interrupt, a lost connection) is exit 1 with no result, because a pod may already have been granted.
* One paid run per head: `run` is refused (exit 3) when `--result` already exists.
* Exit codes of `run` and `session`: 0 it ran (findings and red tests included), 1 a pod was leased and it did not run, 2 usage, 3 refused.
* The second pass must not edit: if the clone or the catching-test folders differ after it, its verdicts are dropped.
* A record that cannot be scrubbed is not pushed; only its outcome is.
* `answer`'s child `run` gets absolute paths only (its folder is the job's own checkout, reused only when its `origin` is the repository's URL). A result that cannot be scrubbed is removed and the head's claim file is kept, so the head is not run again. `ask` waits on the one request it pinned, not the latest.
* PI's spend is read from `message_end` events, and a model PI gives no cost for is marked unpriced, so the cap cannot apply to it. OpenCode's is read from `step_finish` events and priced from the list when it reports 0 (always, on a ChatGPT login); a pass's spend is the larger of its latest whole reading of OpenCode's database (`model-use pass`) and its printed steps, and passes add up; a reading that cannot be priced keeps the pass's last priced one; a pass whose spend cannot be read or priced is never stopped for it (the time limits hold it) and the result's `model_spend.known`, the comment and the lease's `ran` say it.
* A subagent's or a summary's spend is in the database reading, not in the printed steps; with no reading only the main session is counted, and the comment says so. The reading is made on the pod by `model-use` (placed in `<root>/bin` from the suite release, sha256 checked, or from `--pod-tools`; a failed download only means no reading), live inside the pass and once after OpenCode has ended, before the pass's folder `REVIEW_PASS_DIR` (`keys/pass-<pass>`) is deleted. The result's top-level tokens follow the whole reading when it holds more than the printed steps. The reader's line starts with a line break, so a harness line the reading split is joined again. The lease's `ran` says "the record was not kept" only for a record lost on the pod: publication comes after the pool is told. The cap may be passed by the steps under way (the reader looks every two seconds). Cache writes with no price count at the input price, in `review` only.
* The run removes `<root>/keys` on the pod (both keys and OpenCode's private login folder, for PI too) before it fetches the record, so a killed pass leaves nothing; only an interrupted job or a lost connection leaves it on the pod.
* A pass that spends exactly the cap is stopped only at the next step.
* A stop (inactivity, pod cap, spend cap, refused renewal, interrupt, SIGTERM, SIGHUP) releases the lease within a minute whether or not the stuck command returns; SIGPIPE is ignored.
* With `[[tests]]`, `harness`, `commands.second_prompt` or `limits.second_seconds`, an older `review` refuses the key as unknown, so a project moves its pin before adding it.
* Config forms: a **login folder** (`--pool-login` or `POD_POOL_LOGIN`) holds the broker URL, the agent login and this machine's key, and then the config has no `[pool]` and no `ssh_key_file` (both is an error). An **https `repo_url`** (a public repository) needs no deploy key and no `deploy_key_env`. Keys come from the environment, else the secrets files `SECRETS_FILES` names, from the `--settings-from` checkout. `record_dir` may be relative (to the folder `review` runs in); inside a Go module it sits under a folder whose name starts with `_` (`tmp/review/_records`), or the record's catching tests join `./...` and fail `go vet` and `gostyle`.
* Before a lease `run` refuses (exit 3): an existing `--result`, a missing key or login file (named), a head not pushed to `origin`, a cap above the same file's on `origin/<base_branch>` (a config the base lacks is not compared, and that is said), and, with `--pr`, a head that already has the cost marker or a started note by a config login in its last line. After a paid lease it posts one cost comment.
* `[github]` (`marker`, `logins`) and `[store]` (the names of four variables and a literal `prefix`; never values) are optional and needed only by `--pr` and `ask`. The request, started and not-run comments use the marker with the suffixes `-request`, `-started` and `-notrun`: they are not separate keys. The Factory's marker is `fomo-review`; the logins are the two Apps' bots, and a comment counts only from them, as its last line, for the exact head.
* The Factory's `review.toml` fetches Go at `go.mod`'s version in `setup` from a URL and SHA-256 written in the file, checked before the archive is unpacked; a change of `go.mod`'s `go` line changes both. Its OpenCode is at the version of `internal/devpod/pins/pins.toml`, which `check` and a test hold equal. Its one test entry is `catch/` (package `catch`, format `gotest`); caps and limits are the agreed ones ($2.00 model, $0.50 pod, `inactive_minutes` 15 over an 840 s longest limit).
* **The gap:** from the Factory pull requests' landing until the Monitor answers `models.login` (a tools release the Monitor runs) and the CI box's broker is remade with `broker-config`, a Factory branch's review is `not run` (nothing answers, a switch never received is off) and its plan gets the challenger.
* A later pass that meets the plan's limit stops that pass and the run never moves to the paid key; a subscription run needs no paid key held.
* The login request is answered by every Monitor (plain subscribers, no queue group) and the first reply wins; a Monitor with no token answers only after a short wait, so a Monitor that holds one is heard first.
* A config with `[model_login]` needs a `review` release that knows the table; an older `review` refuses it, so the agents package's `review.toml` moves its pin first.

## Avoid
* Stopping a pass because its spend cannot be read or priced: the time limits hold it, and the result and comment say the spend is not known in full.
* Leaving a review's session title to the model: naming a session is a paid call nobody needs.
* A key's or token's text on a command line, in the result, in a record or in an error: keys and the ChatGPT token go up as mode-600 files and are scrubbed from everything kept.
* A `run` command for OpenCode that ignores `REVIEW_PASS_DIR` (its data not under `$REVIEW_PASS_DIR/data`): the database cannot be read, so subagents' spend is not counted and the comment says so.
* A cap raised in a branch's own `review.toml`: the paid run uses the branch's own file but refuses caps above those of `origin/<base>`'s file, and a dropped `[model_login]` where that file has it, so a raise is a pull request the owner approves; with no such file on the base nothing is compared.
* Text of a prompt, plan, finding, path or link in a pull request comment of the exchange.
* A cap, prompt or command for `answer` from a request or a pull request's own files: only the repository's default branch, Linear and the progress command give them.

## Removed
None known.

## Quality
* **Invariants:**
  * The model cap counts every session of a pass, subagents included, and passes add up.
  * A review spends on the paid key only when the subscription is unavailable and the owner's paid-key switch is on, chosen once before the lease (FOMO-116).
  * With no answer from the login service, review uses the paid key only if the last switch value received on this machine was on (FOMO-116).
