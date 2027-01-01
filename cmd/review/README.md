# review

A code review of a branch on a leased pod, one pass over everything the branch changes. A headless harness (a coding
agent run by the project's own commands) reads the branch's diff against its base, with the full source checked out for
context, and writes `findings.json`: whether each claim of the plan's evidence plan is shown, correctness findings
each with a catching test, and push-back points. The tests run, a second pass judges each failure (code bug or wrong
test), and a correctness finding is confirmed only when its test failed and was judged a code bug. The record is kept in a local folder (`record_dir`, default `tmp/review/_records`; nothing is pushed), or on
a branch of the project's repository with `git.record_ref`; a result file says what was found and what it cost.

The pod comes from [`pod-pool`](../pod-pool): `review` requests a lease, renews it every `renew_minutes`, runs the job
over SSH with the host key the grant gives, and releases it on every path. Nothing is rented before a request is
granted and nothing is written when none is.

The request names the repository of the config's `repo_url` as `owner/name` (none for an address that is not GitHub's), so the pool can give the pod that repository's image; a grant that does not name it gives one line, the pod has the pool's default image, and the run goes on.

The request goes in rounds: each asks the pool to wait 60 s and has its own 90 s deadline (the broker refuses a reply
later than its export's 2-minute window), and after a "no pod" reply the tool asks again until `wait_minutes` is used up.
The pool keeps renting a pod it started and grants it to a later round, so no second pod is rented. Only the pool's own
"no pod" after the whole wait is exit 3 (with `refuse_if_full = true` in the config, the pool refuses a request at once when no pod is idle or being rented and `max_pods` is reached, and that "no pod", marked `full` in the reply, is final: exit 3 with no wait; any other "no pod", such as a round that timed out while the pool rents a pod, is asked again until `wait_minutes`). A request that ends any other way (a round's deadline, an interrupt, a signal, a
lost broker connection) exits 1 and writes no result: the pool may already have granted a pod, so the caller must not
read it as "nothing was paid".

```
review run --config F --plan P --branch B --head SHA --prompt FILE --triage-prompt FILE --result FILE [--heartbeat FILE] [--trial] [--pr N] [--asked-by session|daemon|schedule] [--asked-for WHAT] [--pool-login DIR] [--settings-from CHECKOUT] [--deploy-key-file FILE] [--model-key-secret NAME] [--pod-tools DIR]
review ask --config F --pr N --plan P --head SHA --result FILE [--settings-from CHECKOUT]
review ask --config F --fetch RUN_ID --result FILE [--settings-from CHECKOUT]
review answer --daemon-file FILE [--settings-from CHECKOUT] [--pool-login DIR] [--deploy-key-file FILE]
review session --config F --plan P --branch B --head SHA --prompt FILE --result FILE [--heartbeat FILE] [--trial] [--asked-by session|daemon|schedule] [--asked-for WHAT] [--pool-login DIR] [--settings-from CHECKOUT] [--deploy-key-file FILE] [--pod-tools DIR] [--after-arg ARG]...
review needed --base REF --exclude GLOBS --min-lines N [--count-deleted] [--repo DIR]
review rate --records DIR
```

## run

`--pr N` (needs `[github] marker` and `logins` in the config; the repository is `origin`'s, the App is the settings checkout's): before any lease `run` also refuses (exit 3) when a comment on PR N by one of the logins ends with `<!-- <marker>: {json} -->` for this head or has a started note for it (see `ask`), or when the comments cannot be read; after a run that leased a pod (it ran, or failed after leasing) it posts one comment: the headline, at most four bullets that appear only when they apply (the model cut or its spend not known in full, a stop at the pod cap, a pod not released cleanly, a record not kept), and that marker, which holds the cost and counts (`run_id`, `ran`, `head`, `cost_usd`, `model_usd`, `harness`, `model`, the counts); the comment text has no cost line. A failed post is said and does not change the exit status. The comment holds no prompt, plan text, finding text, path or link.

Refuses (exit 3, nothing leased, no result) when `--result` exists (one paid run per head: the caller names the file
after the head), a key is not found, a pool login file is missing, `origin`'s branch is not at `--head` (`git ls-remote origin`, run in the
working repository: an unpushed head would pay for a pod that stops on "head moved"), a cap is above the config file's own on
`origin/<base_branch>` (`model_cap_usd`, `pod_cap_usd`, `limits.harness_seconds`: a branch never raises the caps of its
own paid run, a raise is a change the owner approves; a config the base branch lacks (a new config is approved with its PR), one outside a git work
tree or with no `origin/<base_branch>` is not compared, and that is said), or no pod is granted. Otherwise, on the pod, in a folder of its own for this
run under `work_dir`:

1. uploads the model key and, for an ssh `repo_url`, the repository's deploy key as files (mode 600; never on a command line) and the prompts;
2. clones `branch`, fetches `origin/<base_branch>`, checks the head is `--head`, runs `commands.setup`;
3. runs `commands.install` then `commands.check` (fails here, before the model is called, when the harness is not the one
   wanted), then `commands.run` with the prompt on stdin; the catching tests go in the folders of the test entries (see below);
4. runs `commands.report` (first line: the harness version) and each test entry's command, in order;
5. when tests failed, runs `commands.run` again on the triage prompt, the failures and their output; the pass must not
   edit: if the clone or the catch folder differ after it, its verdicts are dropped;
6. brings the record back, scrubs both keys from every file (whole, and line by line for a multi-line key), writes it to
   `<record_dir>/<run id>/` (`record_dir` is optional: `tmp/review/_records` when left out), or, with `git.record_ref`, pushes it there under `git.record_folder/<run id>/` (the same layout); a record that cannot be scrubbed is not pushed, only its outcome.

The pod's image must provide `git` and an ssh client (the run needs them before any setup; nothing is bootstrapped): a pod
without them fails the run with "git is not installed on the pod image". Locally, `git` and `ssh` must be on the PATH for
the push of the record; on Windows the key file's path is given to ssh with forward slashes.

A `git.repo_url` that starts with `https://` (a public repository) is cloned with no key: `deploy_key_env` may be left out, no deploy key file goes up, `GIT_SSH_COMMAND` is not set and `REVIEW_DEPLOY_KEY_FILE` is not defined; the pod then needs only `git`. A record pushed with `git.record_ref` to an https repository uses the caller's own git credentials. An ssh `repo_url` still needs `deploy_key_env` and its key.

Where the keys come from (never printed, never on a command line): the model key, and an ssh config's deploy key, are read from the process environment (the variable `model_key_env` / `deploy_key_env` names), else from the secrets files that `SECRETS_FILES` names (that variable from the environment, else the layers `internal/secretfile/lookup.go` reads: the base secrets folder first (`settings.env`, `secrets.env`, `secrets.<FOMO_IDENTITY>.env`, `settings.<FOMO_IDENTITY>.env`), then the `.env` of the settings checkout (`--settings-from CHECKOUT`, else the working repository), then the project's own files); the deploy key else from `--deploy-key-file FILE`.

`review run --model-key-secret NAME` is for a caller that reviews other people's settings with its own secrets (`answer` uses it): the caller chooses the keys, so a config cannot name one of the machine's secrets. Given, also with an empty NAME:

* the model key is looked up under NAME only, in the same places; an empty NAME means no paid key;
* the config needs a `[model_login]` subject, or the run is refused before anything is leased: the paid key is only the subscription's fallback, spent only with the owner's paid-key switch on;
* `model_key_env` and `deploy_key_env` of the config are not looked up anywhere;
* the deploy key of an ssh `repo_url` comes from `--deploy-key-file` only;
* a message about a missing key names NAME, `no model key granted` or `--deploy-key-file`, never a variable of the config.

Only the name is on the command line, never a key. `review session` has no such flag.

Pool login: `--pool-login DIR` (default the environment variable `POD_POOL_LOGIN`) is a folder holding `pod-pool.toml` (`[broker] url`), the agent login (`agent.json`, which `pod-pool broker-config` writes; on a computer its own `agent.nk`) and the ssh key to the pods (`agent_ssh_key`; on a computer its own `computer_ssh_key`). With it the config leaves out `[pool]` and `ssh_key_file` (giving both is an error); without it the config must have them. A missing file is refused, named, before any lease. `record_dir` may be relative or left out (then `tmp/review/_records`): a relative one resolves against the working folder the command is run in.

With `work_user` (optional, a user name that exists on the pod once `setup` has run) every command after `install`
and `check` runs as that user (`setpriv`, its own groups and home): both passes, `report`, `test`, the triage's git
fingerprint of the clone and the packing of the record. `setup`, `install` and `check` stay root, and so does the clone;
`setup` creates the user and hands it the clone, the out folder and the model key file; a file the review uploads later is
handed over by the review. Without it every command runs as the pod user, as before. The review uploads secret files as root under umask 077 and hands over only the files, so the project's `setup` must keep `<root>/keys` traversable by the work user (for example `chmod 711`).

Every limit in the file is required; an unknown key is an error. The commands run with bash in the clone and read these
variables (paths and names, never a key's text): `REVIEW_ROOT`, `REVIEW_REPO`, `REVIEW_OUT`, `REVIEW_MODEL`,
`REVIEW_MODEL_KEY_FILE`, `REVIEW_DEPLOY_KEY_FILE`, `REVIEW_CATCH_DIR`, `REVIEW_BASE`, `REVIEW_BRANCH`, `REVIEW_HEAD`.

Test entries: the tests are a list of `[[tests]]` entries, each `{dir, command, format}`: `dir` is the folder of the clone
where the writer puts that entry's catching tests (a plain relative path, used once), `command` runs them (with
`REVIEW_CATCH_DIR` set to `dir`; each command has `test_seconds`) and `format` says how its output is read:

* `pytest`: pytest's output with `-rfE` (a short summary naming `FAILED path::name` and a counts line); a test's id is `path::name`.
* `gotest`: `go test -json`'s event stream (the go command's own non-JSON lines are ignored); a test's id is `<package import
  path>::<TestName>` (a subtest `TestName/sub`), a package that failed with no failed test of its own (a compile error) is
  its import path, and a failing exit with no test result at all is one failure, `go test (exit N)`. A test with subtests
  counts only when it fails by itself; skipped tests are not counted.

The writer's prompt names every folder and each one's format; both kinds of failure go to the triage with the same verdicts
schema. The record keeps each entry's output (`pytest.out`, `gotest.out`; a second entry of one format `gotest-2.out`) and
its folder's files (under `tests/`; with several entries under `tests/<dir>/`). A file with `catch_dir` and `commands.test`
and no `[[tests]]` is one `pytest` entry, as before; giving both forms is an error. An older `review` refuses `[[tests]]`
("unknown key"), so move the pin before adding it.

The harness is named by the key `harness`, which is needed: `harness = "opencode"` is the only value. A file with no
key, or with any other value (`"pi"` included), is refused before a pod is leased, naming `harness = "opencode"`. The name
is the result's `harness`, the lease's `ran.harness` and the cost marker's `harness`.

The harness's output is read as OpenCode prints it (`opencode run --format json`): a `step_finish` event carries `part.cost` and `part.tokens`
(`input`, `output`, `reasoning`, `cache.read`, `cache.write`). OpenCode's cost is 0 on a ChatGPT login, so a step with
tokens and no cost is priced from the Factory's own list (`internal/prices`, the list `model-use` uses): fresh input,
cached input, cache writes (at the shorter cache-write rate: OpenCode gives no duration), and output with reasoning at
the list's rates; cache-write tokens count at the input price only where the list has no price for them. The plan's limit is an `error` event whose `error.type` is `provider.chatgpt-limit`; a failure's
reason is the `error` event's own message. OpenCode prints only its own session's steps, so subagents and a session summary are
counted from its database (below), not from the stream. Subagents are allowed; a title is still best fixed in `commands.run`,
since naming a session is a paid call nobody needs.

The pod is made a Factory host before the project's setup runs: `review` writes the machine-wide host file (`/etc/efiongs-fomo/host.toml`, as root), so the project's own `fomo-agents install` on the pod takes the Factory's choice whichever user runs it. A run from someone's own account writes a file with no `package` line (the Factory's range). `--host-package TAG` writes that release instead: `review answer` hands on the Factory release its own checkout (`--settings-from`) holds, so a pod the daemon's review desk rents runs the release the daemon runs.

An OpenCode pass also gets what OpenCode keeps itself. `review` downloads `model-use` for linux-amd64 from the release it was built
from (its sha256 checked against the release's manifest; `--pod-tools DIR` takes `DIR/model-use` instead, for a build not yet
released) before it asks for a pod, and puts it on a linux-amd64 pod after the set-up. Each pass gets a private folder under
`keys/` named in `$REVIEW_PASS_DIR`; a `commands.run` that keeps OpenCode's data in `$REVIEW_PASS_DIR/data/opencode` (as
`XDG_DATA_HOME=$REVIEW_PASS_DIR/data`) has the pass's whole spend, subagents included, read from that database while the pass runs
(`model-use pass --watch`, a line on the pass's own output whenever the figure changes) and once more after it has ended, and the
folder is then deleted. The readings are kept in the result's `model_spend.reads`, by pass; `final` says it was read after the pass.
A pass's spend is the larger of its latest whole reading and the steps its stream printed, so a reader that dies early cannot
switch the cap off; passes add up, a reading replaces only its own pass's earlier one, and the cap stops a pass when the sum is
over it. The reader looks every two seconds and a step is recorded when it ends, so subagents may finish the steps they are in
after the cap. A pass with no reading (no `model-use`, another pod, a failed command, a folder with no database, a run that
ignores the folder, a job stopped from outside) has no entry, which is not a spend of $0; none of these fails the review.

A pass is never stopped because its spend cannot be read or priced (a `step_finish` line that is unreadable, a model with no
price, a pass that ends with no step): the time limits and the pod cap hold it, and the result's `model_spend.known` says how much was read, the worst
of the passes: absent (all of it), `part` (only the printed steps: the main session), `no_last` (no reading after the pass) or
`unknown` (no reading and no priced step). The comment says "The model's spend is not known in full: only the main session was
counted", "...: the last reading is missing" or "The model's spend is not known: only the time limits applied"; a run cut at the cap
says that instead. The lease's `ran` carries the same as `spend_not_known` and a line in `issues`.

Pod record: `--asked-by` (`session`, `daemon` or `schedule`) and `--asked-for` (an issue or pull request, free text) go to the pool with this machine's host name as the request's `origin`, for the pod's record; without them the pool reads "unknown". When it releases its lease, also after a failed or stopped run, the tool sends `ran` (`result` "ran" or "not run", the harness's name, the model and its cost in dollars, its route, `spend_not_known` and `issues`: up to five fixed lines of what the run met, as the comment says them) and the `--trial` mark, which the pool keeps in the pod's record. A review killed before the release sends neither.

Heartbeat: with `--heartbeat FILE` the tool replaces that JSON file (a temporary name in its folder, renamed, a few tries
on Windows) once a minute and at each stage change, from the first request to the end: `time`, `run`, `plan`, `head`,
`stage` (`waiting`, `setup`, `install`, `model`, `tests`, `triage`, `releasing`, `ended`), `stage_since`, `last_activity`
(the last output of the stage's pod command, or the stage's start), `pod` (`name`, `price_per_hour`), `pod_usd_so_far`
(price times the time held), `model_usd_so_far` (the meter) and, once it ends, `outcome` (`ran`, `not_run`, `refused`).
It never holds the lease id, a pod address or a key. A write that fails is said once and never stops the run. Without
the flag no file is written.

Stops: with `inactive_minutes` (optional; without it there is no inactivity stop) set, a pod that has printed no byte of
output for that long, with no stage change, stops the job with "no activity for N minutes in <stage>", and its pod is
released with removal (the pool removes it instead of keeping it idle). The window must be longer than every limit, so a
silent stage ends by its own limit first. After any stop (inactivity, pod cap, interrupt) the lease is released within a
minute whether or not the stuck command returns, and then the result is written with its cost. SIGTERM (a closed console
on Windows) and SIGHUP (a closed terminal on Linux and Mac) are handled like an interrupt, the release going out before the
record is published; SIGPIPE is ignored, so a line said after the caller died does not end the run. A pass that takes the model's spend past `model_cap_usd` (both passes together) has its process group stopped and
what it had done stays; the job is stopped when the lease's own pod cost reaches `pod_cap_usd` at the pod's real price,
or when a renewal is refused. The result says so.

Exit status: 0 the review ran (findings and red tests included), 1 a pod was leased and it did not run (the result file
says why), or a request ended without the pool's answer (no result: a pod may have been granted), 2 usage, 3 refused (the
pool said there is no pod, or the model login is unavailable: nothing leased).

```toml
model = "model-id"                 # told to the commands as $REVIEW_MODEL
harness = "opencode"               # needed: the harness the commands run; picks how its output is read
ssh_key_file = "/home/me/.ssh/pod"   # its public key is in the pool's rental.public_keys; leave out with --pool-login
model_key_env = "MODEL_API_KEY"
# the model key: the only route without [model_login] below, else the paid fallback
deploy_key_env = "REPO_DEPLOY_KEY"   # holds the key's text; leave out with an https repo_url
wait_minutes = 20
# refuse_if_full = true            # optional: a full pool says "no pod" at once, final (exit 3); a pool with room is still waited for, up to wait_minutes
renew_minutes = 5
inactive_minutes = 20              # optional: no output for this long stops the job; longer than every limit below
model_cap_usd = 2.00
pod_cap_usd = 0.50
work_dir = "/work/review"
base_branch = "main"
work_user = "worker"               # optional
record_dir = "/home/me/records"    # optional, with no git.record_ref: where each run's record goes, as <record_dir>/<run id>/; default tmp/review/_records

[pool]                            # leave out with --pool-login
url = "nats://100.64.0.1:4222"
credentials_file = "/path/agent.json"

[git]
repo_url = "git@example.com:org/repo.git"   # cloned on the pod with the deploy key
# record_ref = "records"             # optional: push the record to this branch instead (needs record_folder, and no record_dir)
# record_folder = "review"
author_name = "reviewer"
author_email = "reviewer@example.com"

[model_login]                      # optional; see "The model login"
subject = "models.login"

[[tests]]
dir = "test/catch"
command = "python -m pytest $REVIEW_CATCH_DIR -rfE"
format = "pytest"

[[tests]]
dir = "go/catch"
command = "cd go && go test -json -count=1 ./catch/..."
format = "gotest"

[commands]
setup = "pip install -r requirements.txt"
install = "npm install -g some-harness"
check = "some-harness --version"
run = 'some-harness --model "$REVIEW_MODEL" --key-file "$REVIEW_MODEL_KEY_FILE"'
report = "some-harness --version"

[limits]
setup_seconds = 600
install_seconds = 300
harness_seconds = 900
test_seconds = 120
triage_seconds = 300
```

### The model login (the ChatGPT subscription)

With a `[model_login]` table (`subject = "models.login"`, the one subject the broker exports) `run` and `session` take the model from the owner's ChatGPT subscription instead of the paid key, the way a dev pod gets its login. An older `review` refuses the table as an unknown key; without it nothing here applies and the key route (`model_key_env`) is as it always was. The paid key named by `model_key_env` (or the secret of `--model-key-secret`) is then only a fallback, and a subscription run is not refused for lacking it.

Before any lease `review` asks the owner's Monitor on the broker, with the pool login it already holds (every pool login is an AGENT login; the MONITOR account exports the subject to AGENT only), waiting at most 10 seconds. The request holds the version; the answer holds the one-hour access token, or none with the reason, and the value of the Monitor's paid-key switch:

```
request   {"v":1}
answer    {"v":1,"token":"<access token>","use_paid_key":false}
no token  {"v":1,"reason":"no ChatGPT login is stored","use_paid_key":true}
```

The route is chosen once, before the lease:

1. **Subscription** when the answer has a token and one tiny Responses answer with it (the config's `model`, `store` false, `stream` true, `input` a list, no `max_output_tokens`) ends in `response.completed`.
2. **Paid key** (the variable `model_key_env` names, or the secret `--model-key-secret` names, from the environment or the settings checkout's secrets files) only when the subscription is unavailable (no token, HTTP 401, or the plan's limit: HTTP 429 or a failed stream with code `subscription_sharing_usage_limit_exceeded`), the switch is on and the key is held.
3. Anything else is `review: not run (<reason>)`, exit 3, nothing leased: the reason names OpenAI's code and message (never the token) and the Monitor's fix (open the Monitor and sign in; wait for the limit, or turn on the paid-key setting); another code, a cut stream, or an open switch with no key held is never answered with the key.

With no answer (the PC is off or rebooting) the switch value `review` last received on this machine counts, kept (value and time, never a token) in `model-login-switch.json` under `efiongs-fomo` in the user's cache folder, so a new process has it; none ever received counts as off.

The run never moves to the other route: it asks again before each model pass (writer, triage, or the session's pass), uploads the new token as the mode-600 model key file and scrubs it like the key, and a limit at a later pass stops that pass (the result says so; the triage's verdicts are then missing). The pod's commands read the token from `$REVIEW_MODEL_KEY_FILE` and the route from `$REVIEW_MODEL_ROUTE` (`subscription` or `paid`; the key route always says `paid`): on `subscription` the `run` command gives the harness the token and removes it when the pass ends; on `paid` it sets `OPENAI_API_KEY`.

The result's `model_route` and the lease's `ran.route` name the route. A subscription run's model figure (`cost.model_usd`, `model_spend`) is the harness's estimate, not money: the spend line says `$0.00 billed`, the cost marker's `model_usd` is 0 and its `cost_usd` the pod's alone, and the marker names the `route`. The model cap still stops a pass.

### The result

JSON at `--result`, scrubbed of both keys: `plan`, `branch`, `head`, `run_id`, `model`, `trial`, `ran`, `not_run`,
`harness` (`opencode`), `model_route` (`subscription` or `paid`; a subscription run's `cost.model_usd` is an estimate, not money), `record` (the folder on the records branch), `record_note` (set when the record came back empty or without the tool's own
files, so zeros are not read as findings), `findings_note`, `left_out_note` (the findings were read, but `left_out` is not a list of strings), `published`, `publish_note`, `release_error` (the lease could
not be released; the pod's cost is then its own time at its price, without the idle bound), `harness_version` (the first line `commands.report` prints: the harness's version, or why another one than the wanted one ran);
`counts` (`evidence_shown`, `evidence_gaps`, `correctness`, `confirmed`, `unconfirmed`, `push_back`); `confirmed` and
`unconfirmed` (each finding, with the triage's evidence or why it is not confirmed); `tests` (`written`, `passed`,
`failed`, `code_bugs`, `wrong`, `untriaged`, `wrong_rate`: wrong over written less untriaged, null when none judged);
`triage`; `failed_tests`; `cost` (`pod_usd`, `idle_usd`, `lease_total_usd` as the pool reported them at release; `idle_bound_usd`, the most the
pod's idle after the release can cost, `idle_minutes` at its price; `charged_usd` = `pod_usd` + `idle_usd` + `idle_bound_usd`,
the number to count for the lease, an overcount of at most `idle_minutes` of pod time when the pod is reused sooner and
never an undercount; and `model_usd`, the harness's own estimate); `model_spend` (`cap_usd`, `spent_usd`, `cut`, `unpriced`, `known` when the spend was not read in full, `reads`, tokens); `pod_cap`
(`cap_usd`, `stopped`).

### findings.json

```json
{"evidence": [{"claim": "the branch rejects an empty name", "shown": true, "how": "go test ./name -run TestEmpty: pass"},
              {"claim": "a retry keeps the order", "shown": false, "how": "no test runs two retries"}],
 "correctness": [{"id": "c1", "title": "Save drops the last row when the list has one item", "test": "<test id as the runner names it>",
                  "evidence": "store.go:88 loops to len-1
go test ./store -run TestSaveOne: fails"}],
 "push_back": [{"point": "Lock held across the whole request
A lock covers the whole request.
Cost if left: slow requests queue behind it.
Change: lock only the write.",
                "evidence": "server.go:41 Lock before parse"}],
 "left_out": ["Finding: a log line is misspelt | impact Low: no priority names it | likelihood High: every run prints it | proof: none | done: left"]}
```

Every claim has a `how`: for a shown claim what shows it (test id or command and its result, or path and line; one line, no reasoning), for one not shown what is missing. `findings.json` is the audit record, stored with the run's record; a report for people shows the counts and the claims not shown, not the `how` of a shown one. A file without `how` still parses and counts alike. `left_out` is optional: one string for each finding the reviewer did not report, as the prompt asks. It stays in the record's `findings.json` and is in no count, headline or pull request comment; a value of another shape loses no other finding and sets the result's `left_out_note`. `title` is one claim; a `point` is four lines: a summary (a label of a few words that names the claim, stands alone and does not soften it), the claim, `Cost if left:` and `Change:`. A report for people may show only a point's summary line and the answer to it; an agent reads the whole point. `evidence` is references with their result (path and line, command and
result), never a retelling of how the reviewer worked. A parser may rely on the keys and on a line a prompt asks to
lead `title` or `point`; the keys do not change.

The tool appends to the prompt where to write it. Prompt templates to start from are in [prompts.md](prompts.md).

## ask

`review ask --config F --pr N --plan P --head SHA --result FILE [--settings-from CHECKOUT]` is `run` for a machine with no pool login (a dev pod): it never leases a pod or holds the model key. It asks the answering service (a daemon that holds the pool login) on pull request N, waits for its answers, and on a result reads the run's record from the CI bucket and keeps it where a local run does: the result at `--result`, the record in `<record_dir>/<run id>/`. It pushes nothing, so no record setting of the config is refused: with `git.record_ref`, or with no `record_dir`, the copy goes to `tmp/review/_records/<run id>/`. It needs `[github]` (marker and logins) and `[store]` in the config. `--head` is the full commit id and `--plan` a plain name.

The exchange is comments on the pull request, each ending with a hidden marker as its last line (`<marker>` is `[github] marker`). A comment counts only when one of `[github] logins` wrote it, as its last line, for exactly this head: anyone can comment on a public pull request.

| Comment | Last line | Holds |
| --- | --- | --- |
| request (the machine) | `<!-- <marker>-request: {"head":"<head>","plan":"<plan>"} -->` | the plan key and the head, one sentence |
| started (the service) | `<!-- <marker>-started: {"head":"<head>"} -->` | that this head's one run is used |
| not run (the service) | `<!-- <marker>-notrun: {"head":"<head>","reason":"<why>","request":<id>} -->` | a fixed short reason; `ask` prints it as plain text and never acts on it. With `request` (the request comment's id) it answers that request only; without it, every ask of the head. A not-run headline of a run keeps only the tool's fixed opening of its reason |
| result (the service) | the cost marker of `run --pr`: `<!-- <marker>: {"head":..,"run_id":..,"ran":true,"cost_usd":..,...} -->` | the headline; the marker holds the cost, counts and run id |

No prompt, plan text, path or link is in any of them. `ran` is false for a run that leased a pod and did not run.

`ask` refuses (exit 3, nothing posted) when `--result` exists, when the comments cannot be read, or when the head already has a cost marker or a started note (the refusal for a cost marker names `review ask --fetch`). A request of this head's own that nobody has answered is waited on, not posted again. It waits at most 30 minutes from the request for "started", then at most 90 minutes from the started note for the result, reading the comments once a minute, and says `review: asked`, `review: started` and `review: answered` as they come. A time-out ends with `review: not run (<reason>)`.

On a result `ask` reads `ci-logs/catching/<run id>/` from the bucket with the machine's read key (the variables `[store]` names, from the environment or the settings checkout's secrets files; no `cistore` command), into a folder beside the record's place that moves there whole, and the result last: a record that cannot be read (nothing stored, a file name that leaves the folder, a hash that does not match) leaves neither. `review ask --config F --fetch RUN_ID --result FILE` reads it again.

Exit status: 0 a result with its record; 1 "not run" after "started", a run that leased a pod and did not run, the 90-minute time-out, or a record not read (a pod may have been paid); 2 usage; 3 refused, "not run" before "started", an interrupt before it, or the 30-minute time-out (nothing paid). `run --pr` also refuses (exit 3) a head with a started note, so a run on a machine with a pool login and the service's never both pay for one head.

```toml
[github]
marker = "example-catching"
logins = ["session-app[bot]", "answering-app[bot]"]   # the machine's App, the service's App

[store]                       # names of variables, not values; ask only
endpoint_env = "STORE_ENDPOINT"
bucket_env = "STORE_BUCKET"
key_id_env = "STORE_READ_KEY_ID"
secret_env = "STORE_READ_SECRET"
# prefix is optional and ignored, whatever it holds: records are in ci-logs/catching/ (an older `review` needs the key)
```

## answer

`review answer --daemon-file FILE [--settings-from CHECKOUT] [--pool-login DIR] [--deploy-key-file FILE]` is the job the landing daemon's review desk starts for a request a session made (`ask`). It takes no request data: it finds, itself, the oldest request on the daemon file's `[reviews]` repositories that was started and has no answer, and checks it again just before the run (the request still unanswered, its plan the branch's `wip/<plan>`, its head the branch's present head, its own started note the only one, no result for the head). It reads, from each repository's default branch only (never from the request or the pull request's head, so neither can set a cap or a command), the review settings (`[reviews.repo] config`, with the daemon file's `[reviews.marks]` filled, and `@DEV_BOT@` and `@DEV_EMAIL@`, where those give none, from the `dev_bot` and `dev_bot_id` of the repository's `factory.toml` on that branch) and the two prompt templates (`template`, from `template_from` when set; the headings `## Review prompt template` and `## Triage prompt template`, each with one fenced block holding the blanks `<branch>`, `<the plan's description>`, `<each step's text and evidence plan>`, `<the progress log's path>`; a template that lacks one is not run). The plan and its steps (the sub-issues titled `Step N`) come from Linear (the login of `--settings-from`'s environment, as `linear` has it). The progress log's link comes from the `[reviews] progress` command, run with the plan's slug as its last argument: its first output line is the link, no output means the plan has no entries, and a failure or anything but a link is one sentence in the prompt (the review still runs).

The settings must give a `[model_login]` `subject`: without one the paid key would be spent whatever the owner's paid-key switch says, so the request is answered `Review: not run` before anything is claimed, started or leased.

It then runs `review run` once for the head, as a child of this program in a git folder of its own (`<dir>/tmp/review/checkouts/<owner>_<name>`, `origin` the config's `repo_url`), with `--asked-by daemon`, and answers on the pull request with the run's cost comment, or `Review: not run: <reason>` (naming the request) when it did not run, with a reason from a fixed list; what a tool, GitHub or Linear said goes to the job's output only. A result file is used whatever the exit status. Without one, exit statuses 2 and 3 mean nothing was leased; any other leaves `<dir>/tmp/review/catching-<head>.running`, and the head is never run again until that file is deleted by hand. The record goes to `catching/<run id>/` of the log store (below its `ci-logs/` folder), one fixed folder that no setting names, without the tool's output, which is kept beside it. No setting chooses where the run writes on this machine either: the copy of the settings `run` is given has `record_dir` set to `<dir>/tmp/review/records` and no `git.record_ref` or `git.record_folder`, so nothing is pushed, and a missing or wrong one of them refuses no review. A comment that cannot be posted is kept in `<dir>/tmp/review/catching-<head>.comment.md`. It hands `run` `--model-key-secret` with the repository's `model_key_secret` from the daemon file, empty when it names none, so the repository's settings choose no key (`model_key_env` and `deploy_key_env` are ignored). With none, the review has no paid fallback: it runs on the subscription only. The keys it sends (the model key under `model_key_secret`, the text of the repository's `deploy_key_file` and of the `--deploy-key-file` given to `answer`) and the progress link are removed from everything said, posted and kept.

A `[[reviews.repo]]` may name the secret that holds its model key with `model_key_secret` (the name, never the key; the secret is found as `run` finds a key). It may name its own deploy key with `deploy_key_file` and `ssh_command` (both or neither): the job's checkout then reads the repository with that ssh command, `review run` is handed the key as `--deploy-key-file` in place of one given to `answer`, and the key is removed from what is kept like the others. A central Droplet's daemon file names them, and its job takes no `--deploy-key-file`; its `--settings-from` is the Factory's own folder, whose `.env` names the box's secrets file.

A config key this `review` does not know (the repository's config needs a newer one) makes the child `run` refuse before leasing, and the request is answered `not run` with the refused reason.

Exit status: 0 a request was answered, 1 there was none, 2 usage.

## session

One headless pass that may edit the clone, then the project's own command on what it left. It is `run` without the
writer, the tests and the triage: the same lease, caps, limits, scrub, heartbeat, result file and exit statuses (0 the
session ran, 1 a pod was leased and it did not, 2 usage, 3 refused), the same upload of the keys as files, the same clone,
`setup`, `install` and `check`. Then, in order:

1. `commands.run` once with `--prompt` on stdin, as the work user (`limits.harness_seconds`, `model_cap_usd`);
2. only when the pass ended on its own with exit 0, `commands.after` as the work user in the clone the pass left
   (`limits.after_seconds`), once, with `--after-arg` values as its `$1`, `$2` ...; its output and exit status are kept;
3. the record is brought back, scrubbed and kept as for `run`, and the lease released.

A pass that took the model's spend past `model_cap_usd`, ran past `harness_seconds`, failed, or was stopped by the pod
cap, the inactivity window, a refused renewal or an interrupt runs no after command; `not_run` says which. The after
command's own failure is not a failure of the session: the session ran, and `session.after_exit` has its status. The
file needs `commands.after` and `limits.after_seconds` and does not need `commands.report`, `[[tests]]` (or
`catch_dir`, `commands.test`) or the test and triage limits; `inactive_minutes` must also be longer than
`after_seconds`. A file for `run` may carry the same keys; `run` ignores them.

Second pass (OpenCode only; `second_prompt` with another harness is refused at load). With `commands.second_prompt` and
`limits.second_seconds`, after a first pass that ended on its own with exit 0 the prompt command runs in the clone (as the
work user, under `after_seconds`); its standard output is the prompt of a second `commands.run` pass, and no output skips
that pass. Both passes spend from the one `model_cap_usd`, each has its own time limit, and `pod_cap_usd` covers the run.
A second pass that fails, runs past its limit, crosses the cap or meets the plan's limit does not lose the first: the after
command still runs. Each pass's final message (the text of the last finished step of its stream) is written beside its
output, as `session.final.md` and `second.final.md` in the record's out folder; a stream with none writes no file and says
so on the run's output and in `session.final_note`. The prompt and after commands read, as variables, `REVIEW_FIRST_FINAL`
and `REVIEW_SECOND_FINAL` (those files' paths) and `REVIEW_SECOND_END`: `ended`, `skipped` (no prompt), `failed`, `timeout`,
`cap` (the model cap) or `limit`; the result's `session.second_end` has it too. Without
`commands.second_prompt` none of this exists.

Further keys: each `[[secret_files]]` entry names a variable on the caller (`env`) and an absolute path on the pod
(`file`). The tool uploads the variable's text there as it does the model key (mode 600, never on a command line, scrubbed
from the record, the result and what it says), and, with a `work_user`, hands the file to that user once `install` has
run. Its folder must be one the work user can enter: put it under a folder `setup` makes reachable (`$REVIEW_ROOT/keys/`
is the model key's own). A variable that is empty refuses the session (exit 3). The files are deleted before the pod is released for another lease, however the run ended; a pod whose files cannot be deleted is removed instead. An `--after-arg` is on the pod's command
line and in no key's place: never give a key in one.

The record has `session.out` (the pass's output), `after.out` (the after command's), the install output and the prompt.
The result has `ran`, `not_run`, `record`, `cost` (as for `run`), `model_spend`, `pod_cap` and
`session` = `{pass_exit, after_ran, after_exit, after_output (the last 20000 bytes; the record has all), after_note}`;
`counts`, `tests` and the findings fields are empty. `review rate` leaves sessions out. Heartbeat stages are `waiting`,
`setup`, `install`, `model` (the pass), `after`, `releasing`, `ended`. The run id is `<time>-session-<plan>-<head>`.

Keys a session's file adds to the one `run` uses (each `[[secret_files]]` table goes with the other tables, after the
top-level keys):

```toml
[[secret_files]]
env = "APP_KEY"                       # the caller's variable holding the key's text
file = "/work/review/keys/app.pem"    # on the pod

[commands]
after = 'bash scripts/publish.sh "$@"'   # runs in the clone as work_user; $@ are the --after-arg values

[limits]
after_seconds = 300
```

## needed

`review needed --base origin/main --exclude 'docs/,*.md,test/' --min-lines 30` prints `yes N` or `no N`: N is the added
lines of `git diff --numstat <base>...HEAD` in files no pattern excludes (a pattern ending in `/` is a folder from the
root, one with no `/` matches a file's name, others the whole path). Only added lines count, unless `--count-deleted` is
given: then deleted lines count too, so a branch that only deletes code still needs a review.

## rate

`review rate --records DIR` reads `DIR/<run>/result.json` (a checkout of the records folder) and prints, per plan and
overall, the findings by kind, confirmed code bugs, wrong tests and the wrong-test rate. Trials, runs that did not run
and untriaged tests are left out of the rate.
