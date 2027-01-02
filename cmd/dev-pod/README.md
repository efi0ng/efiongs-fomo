# dev-pod

Brings up, lists and drops a **dev pod**: a machine the pod pool rents for one agent session and keeps until it is dropped, goes idle with everything pushed, or reaches the pool's cap on its age. It runs on Windows, Mac and Linux with no OpenSSH client: SSH is built in.

A dev pod idle for the project file's `idle_minutes` (for example 30) with everything pushed is removed; idle with unpushed work, it is kept; the pool's age limit (for example 12 hours) is the hard limit and removes it whatever it holds. The pool alone does not remove an idle dev pod: the guard this tool starts on the pod does (see "The idle guard").

```
dev-pod up   [--config F] [--machine F] (--plan P | --quick-fix KEY --words W) --harness claude|opencode [--no-session] [--idle-minutes N] [--gpu] [--latest] [--pod-tools DIR] [--asked-by session|daemon|schedule] [--asked-for WHAT] [--json]
dev-pod drop [--config F] [--machine F] NAME [--force] [--json]
dev-pod list [--config F] [--machine F] [--json]
dev-pod target new-account --user NAME --folder PATH [--exclude-defender] [--dry-run]
dev-pod target login   [--config F] [--machine F] --target NAME --harness claude|opencode [--pod-tools DIR]
dev-pod target session [--config F] [--machine F] --target NAME --harness claude|opencode (--plan P | --quick-fix KEY --words W) [--product repo[:root]]... [--cwd PATH] [--progress-token FILE]
```

* `up` asks the pool for a CPU dev pod (`--gpu`: one with a graphics card), confirms its lease, logs in as root with the pool's key, puts the caller's own key on root and on the work user, uploads the secret files, runs `commands.setup` as the work user (with `--latest`, `commands.update.<harness>` too; so the set-up can use a secret file), asks for the pod's job token when the file has `[report]` (see "Reports"), and starts the idle guard. It prints the pod's name, price and an `ssh` line (`--json`: `name`, `price_per_hour`, `address`, `port`, `user` (the work user), `host_key`, `known_hosts` (when pinned), `reports`, `report_note`, `key_file`, `ssh`). A pod that is kept because its session did not start ends `up` with exit 3; with `--json` stdout still has the same object plus `error` (the reason), so a caller reading only stdout finds the pod. A pod that will not report (no `[report]`, a token that was refused or could not be put on the pod) is brought up all the same, and `up` says so: `the pod will not report (<why>)` (`--json`: `reports` false and `report_note`). The lease is confirmed (the one renew) as the last stage, once the guard runs: the pool ends a lease nobody confirmed after its first `lease_minutes`, so an `up` that is killed leaves no pod, and the whole set-up must fit in that time. A failure at any stage after the grant, Ctrl-C included, removes the pod; the reason names the stage. A failed set-up's output is in the reason, with every secret removed.
* `up` names a repository in its request to the pool, as `owner/name`: the address of the first of `repos` (`clone_from`, else the origin of the repository of the same name that `up` runs in; none when neither says). The pool gives the pod that repository's image. When it has none (or predates repositories), `up` adds one warning: the pod has the pool's default image.
* Without `--latest`, `up` then brings the session's harness to the version this release pins (`internal/devpod/pins/pins.toml`), an older one too, so a lowered pin takes a bad release off the pods; an equal version downloads nothing. It runs before the workflow package and the harness settings. The new version is installed beside the image's as the work user, with the node and npm of `/opt/node24/bin` first, and takes its place only when it prints its version. A registry that has not answered in 30 seconds, or a download not finished in 3 minutes, is given up; `up` then warns (`<harness> was not updated to the pinned <version>, the pod keeps <version>: <reason>`) and the pod comes up on what it has. It never installs a harness the pod lacks.
* With `--harness claude`, the set-up ends by looking for `claude` on the pod, as the work user, after the project's set-up (or setup hooks) and after `--latest`. Without it the `set-up` stage fails, before any session, and the pod is removed: run `install-claude-code` in the project's set-up or in its image ([the pod image](../../images/pod/README.md)). `--harness opencode` does not look.
* `up --asked-by` (`session`, `daemon` or `schedule`) and `--asked-for` (an issue or pull request, free text) are sent to the pool with this machine's host name as the request's `origin`, for the pod's record; without them the pool reads "unknown".
* `drop` looks on the pod, as the work user, for unpushed work: uncommitted files, stashes, and commits no remote-tracking branch contains (any local branch, any detached head), in every worktree of each repository in `repos` and of every other repository under the work user's home (hidden folders directly under the home, `node_modules` and pytest's own `pytest-of-<user>` folders are skipped; a worktree whose folder was deleted counts by its recorded head). It names each in one line (a worktree's uncommitted files are one line: its folder's name, the number of files, and the lines added and removed, untracked files included) and stops with exit 1 on any, on a look that failed or timed out (those count as unpushed) and on a pod that does not answer. `--force` skips the look. Either way it then releases the pod by name with removal. When the pool does not answer, it clears the pod's lease marker over SSH (root, the caller's key) and the pod removes itself within minutes; with neither answering, it says the pod is still running and that the pool removes it at its cap. The pod's address then comes from a record `up` keeps in the user's config folder (`dev-pod/pods`; address and host key, no secret). `up` and `list` forget the Herdr machine and record of a pod the pool no longer lists only when the record is over 10 minutes old (the pool lags a rental).
* `list` prints each dev pod: name, plan, age, price, cost, whether the session is working or idle, and whether anything is unpushed (`can't tell` for a pod that does not answer). `--json` prints an array.
* `drop --json` prints one object, whatever the outcome: `{"name", "dropped", "refused", "lines"}`. `refused` is `"unpushed"` (the pod holds unpushed work; `lines` are what the look printed), `"look_failed"` (the look ran and failed, so its work counts as unpushed) or `"no_answer"` (the pod, or the pool that knows it, did not answer), else `null`; `lines` says what happened (for a drop that worked, its result line). The exit status is as without `--json`, 1 for a refusal, and stderr still holds `dev-pod: <reason>`.

* `--pod-tools DIR` (on `up` and `target login`) is for testing a build before its release, when the release has no such tool yet. For each of `pod-login`, `fomo-agents` and `model-use` (a target: `pod-login`, or `pod-login.exe` for a Windows target), `DIR/<tool>` is placed when that file exists, a linux-amd64 binary (the pod's platform), with the same mode and owner as a release-placed one and one line `note: <tool> placed from DIR (sha256 <hex>), not from the release`; a tool not in `DIR` comes from the release as usual, with its manifest check. A folder that does not exist or holds none of the tools is refused before anything is rented (exit 2), naming it. Without the option nothing changes.

Flags may come before or after a positional name (`drop NAME --json` and `drop --json NAME` are the same); a missing name, two names or an unknown flag is exit 2.

`--config` is the project's file; without it, `factory.toml`'s `[dev_pod] config` names it (a path from the folder holding the nearest `factory.toml`, inside it). `--machine` is this machine's file (see "The machine file"); without it, `<user config folder>/efiongs-fomo/dev-pod.toml`. `up --idle-minutes N` is `idle_minutes` for that pod alone.

The look needs each repository to be a full clone: in a single-branch clone, a branch pushed under another name leaves no remote-tracking branch, and its commits count as unpushed.

## The workflow package

For each of `repos` whose `factory.toml` (at its root, the project's own) has an `[agents]` table, `up` places the Factory's workflow package into that clone's `.fomo/` folder. Each file is read on the pod after the set-up and parsed as TOML: a comment or a string holding `[agents]` does not count, and a repository without the table (or the file) is left as it was. After the set-up (and the harness's update, so the harness is current first) `up` downloads `fomo-agents` from the release of the suite this `dev-pod` was built from, checks its sha256 against that release's `manifest.json` and puts it on the pod as `/usr/local/bin/fomo-agents` (the pod needs no image change; it must report `x86_64` or `aarch64` Linux). It then runs `fomo-agents install --project --config <repo>/factory.toml <repo>` as the work user in each such clone, and no home-folder install. It writes no environment variable and nothing in the work user's own settings. A pod session loads `.fomo/` only through `fomo-agents run <harness>` (which also passes the orchestrator model of `[agents.<harness>] model`) or `claude --plugin-dir .fomo`; OpenCode also finds it through the pointer settings the project tracks (`fomo-agents check` names any missing).

A pod no longer gets the orchestrator model in the work user's settings: a session started with `fomo-agents run` has it, one started plainly has the harness's default.

The keys are the tool's (see its README): `[agents] package` (a release tag; absent: the latest), `harnesses` (the harnesses the project supports; absent: all), `[agents.<harness>] model` and `[agents.<harness>.models]` (agent name to model). What the table leaves out gets the package's defaults.

The tag and the tool's warnings are in `up`'s output (`workflow package <tag>`, then each `warning:` and `note:` line; `--json`: `package` and `warnings`). A warning never fails `up`:

* `--harness H` with `harnesses` given and H not in it: a warning, and H gets the package defaults.
* A model the harness does not take (named with the harness and agent): the harness's default model is used.
* A `dev-pod` that is a local build (`(devel)`), a suite release without `fomo-agents` or without a binary for the pod, a failed download or a sha256 that is not the manifest's: the package is not placed, a warning says why, and `up` goes on.
* A `factory.toml` that is not valid TOML: not placed in that repository, with a warning.

A non-zero exit of `fomo-agents` in any repository (a bad `[agents]`, a version no release meets, a failed write) fails `up` at the set-up stage; a `warning:` line of a run that exits 0 (a kept `.fomo/`) reaches `up`'s output, its output in the reason with every secret removed.

## Exit codes and output

`0` done. `1` `drop` refused for unpushed work, a failed look or a pod that does not answer. `2` wrong command line. `3` anything else (no pod, a failed stage, a pool that gave no answer). Results go to stdout; stderr holds only `dev-pod: <reason>`. `up` prints, without `--json`, a start line (`bringing up a CPU pod for P (claude)`), then the pod's name, price and time to ready (`NAME is ready in 142 s at $0.31 an hour`), where the session runs (or the ssh line), the notes and warnings; one `dev-pod: <cause>` line on stderr for each failure. With `--json` the result is one object (`ready_s` and `session` are in it) and nothing else is printed.

## The idle guard

It runs on the pod as root. The session is idle while no program the work user started is working, apart from the names in `idle_ignore`; a zombie is not running. A program restarts the clock when it is new since the previous check (every 30 s; a process is known by its PID and start time), when its `/proc` stat cannot be read, or when its CPU time (its own and its finished children's) has risen since: the session's own `git` counts, and so does a slow poller such as `pr_watch`; a program blocked for good (a leftover background command) counts at its first check only. The look at unpushed work that `list` and `drop` run does not count. `dev_pod list` shows the guard's own state, which the guard writes each check to a file only root reads; a file older than 3 minutes shows nothing, and a pod whose guard writes none (an older guard) gets a one-shot check that counts every program as new. Idle for `idle_minutes` with nothing unpushed, it clears the pod's lease marker and the pool's watchdog removes the pod; unpushed work, or a look that fails, leaves the pod. A command an ignored program ran and waited for between two looks counts as work: the CPU time of that program's finished children has risen. A program also in `idle_ignore_children` is let off that too: a terminal server runs commands of its own (Herdr's core asks `git` every minute) and would keep every pod. It reads `/proc`, so it needs no systemd and no `ps`. The pod needs `sh`, `git`, `timeout`, `setpriv`, `getent`, `bash` and an SSH server, and for reports `jq` and `cistore`.

It looks for unpushed work every minute while the session is idle and every 5 minutes while it works, and the removal waits for a look, taken in the step that reaches the idle time, that found nothing (a look that failed or ran out of time reports `unpushed` null, "can't tell", never "pushed", and never clears the marker). Its own look and status command run in turn with the idle check, never beside it, each within a time limit and killed with everything it started, so neither ever counts as work or restarts the clock. A hung look delays the removal by at most its limit (60 s, plus a 2 s kill); a hung status command or report delays none (the removal is decided before the status command runs, and a report is sent in the background, one at a time, within 45 s).

After it clears the marker the guard keeps running and keeps reporting, with `removing` true, so a removal that fails does not go silent. If the session works again after that, the guard does not write the marker back (the watchdog removes the pod) and the report says `working` with `removing` true.

## What waits on the owner

With `[needs_you]` in the project file (it needs `[report]`: the broker is reached through cistore's session), the guard runs the pod's `needs-you sync` every `every_seconds` (at least 30), in the background and one at a time, as `cistore needs-you -- needs-you sync --bus-stdio --config <file>`. `cistore` runs as root and the `sync` as the work user: the work user reads the harness records and types the owner's answers, and sends each broker request as a line to `cistore`, which passes it to its session, the only holder of the job token and the broker connection. The work user can reach neither: the session's socket is in root's folder and takes the request from root only, and the request is sent under the session's own job, so a list can never land under another name. The `sync` file is the project's (it is not made by `up`): `source = "pod.<id>"` (only a label here: the service names the source by the job), a `state_dir` the work user can write, and no `[broker]`. `hc` and the harness records must be readable by the work user; a session in tmux (not `hc`) is not seen.

* The run is stopped after `timeout_seconds` (at least 90: `sync` may wait up to 60 s on the owner's unfinished draft to type) and killed with everything it started. It is never waited for, so a hung or failing `sync` holds up no report, idle clock or removal. The guard takes `needs-you` and what it runs (`hc`, the harnesses) for no work: it adds the binary's name to `idle_ignore` and `idle_ignore_children`.
* A pod whose last good run (at most three runs old) says a question is open is kept for `keep_hours` of idle time instead of `idle_minutes` (12 hours: the pool's own limit; the owner may shorten it later), and the report's `goes_in_s` counts to that. When a good run sees the list empty again the idle clock starts again from that run. A run that fails (a non-zero exit, a service that answered nothing, a run that ran out of time) is a good run for nothing: after three minutes without one the idle rule alone applies, so a failing `sync` keeps no pod. The question count is what the last accepted list held, so the work user can only keep its own pod, as long as the pool allows.
* Needs `needs-you`, `cistore`, `setpriv`, `getent` and `timeout` on the pod. The guard keeps the last run's error output in `/var/lib/pod-pool/dev-report/needs.err` (root's).

## Progress entries

With `[progress]` in the project file (it needs `[report]`), the guard sends the notes of a plan's log that the session leaves in `spool`, a folder the work user writes: one JSON file each, `{"key","text"}`, named for its time (a name that starts with a digit; a name that starts with a dot is a file being written). The pod never holds a bucket key; the notes go through `cistore progress`, root's, to the relay in `cistore serve`.

* Every check with files waiting, the guard starts a send in the background, one at a time, oldest first. It reads each file as the work user (so only what that user can read), scans the entry's text with `gitleaks stdin --no-banner --report-format json --report-path - --exit-code 2` (its report is read once and never printed, logged or kept), replaces every occurrence of each secret it found with `[REDACTED]`, and sends the redacted entry, re-encoded as the same `{"key","text"}`. The file is deleted when the relay answers `ok`. The report counts the redactions, never what was redacted.
* The scan fails closed. A scan that cannot say (no `gitleaks`, a failed run, a timeout, a report that cannot be read) or a send that fails leaves the file where it is and stops the run; the next check tries again. A secret found never sets a file aside: it is redacted. A file over 32 KB, a text over 16 KB as sent, a file that is no entry, or a relay that refuses the entry (`cistore progress` exit 3) moves the file to `refused/` in the spool: it is never sent, never held in the pod's way and counted in the report.
* Files waiting hold the lease marker for at most 30 minutes after the pod would otherwise be idle (`idle_minutes`, or the `[needs_you]` keep time); then the guard clears it anyway, and entries still unsent go with the pod. The report's `goes_in_s` counts the hold.
* Needs `gitleaks` and `jq` on the pod (`gitleaks` key: its path, when it is not on root's path).

```toml
[progress]                             # optional, needs [report]
spool    = "/home/worker/.spool/progress"   # an absolute path on the pod, a folder the work user may write
gitleaks = "/usr/local/bin/gitleaks"        # optional: the one on root's path when empty
```

## Reports

A pod that asked for a token reports its state every 60 s, through `cistore report`, to whoever watches the pods (the monitor reads them with `cistore.reports`). The message is the envelope every kind of pod uses, `{"v":1,"kind":"dev","every_s":60,"body":{...}}`; the body is:

| field | |
|---|---|
| `state` | `"working"` or `"idle"` |
| `idle_s` | seconds since the session last worked (0 while working) |
| `unpushed` | `true`, `false`, or `null` when the look could not tell |
| `unpushed_detail` | at most 10 lines naming what is unpushed (empty unless `unpushed` is true) |
| `goes_in_s` | seconds until the guard removes the pod: a number only when the session is idle and everything is pushed, else `null` |
| `removing` | true once the guard has cleared the lease marker |
| `progress_unsent` | the files waiting in the progress spool (see "Progress entries"); `null` without `[progress]` |
| `progress_refused` | the files set aside in the spool's `refused/` folder (too big, no entry, or refused by the relay); `null` without `[progress]` |
| `progress_redacted` | how many secrets the scan has found and the guard replaced with `[REDACTED]` since it started; `null` without `[progress]` |
| `status` | the one JSON value the project's status command printed, or `null` |

```json
{"v":1,"kind":"dev","every_s":60,"body":{"state":"idle","idle_s":600,"unpushed":false,"unpushed_detail":[],"goes_in_s":1200,"removing":false,"progress_unsent":null,"progress_refused":null,"progress_redacted":null,"status":{"branch":"main"}}}
```

The report is built with `jq`, so a name with any bytes cannot break the JSON; it is at most 8 KB (over that, the detail and status are left out). The status command runs as the work user, in its home, like the look and in turn with the idle check, at most 20 s, once for each report; its first line (4 KB at most) goes in as `status` only when it exited 0 and is exactly one JSON value.

The `usage` command (the pod's tokens by model; `up` places `model-use` at `/usr/local/bin/model-use` on every pod, from the suite release, checked against its sha256) runs the same way, at the first step and then at most every 10 minutes. Its first line is sent through `cistore report` as a message of its own, never part of the report, only when it exited 0, is one JSON object of kind `usage` within 8 KB and differs from the last one sent; once more, whether changed or not, when the guard starts removing the pod. A run that fails or hangs sends nothing and delays no removal; a report send still running does not stop the removing send. A pod removed between two sends loses at most 10 minutes of figures.

`up` asks the broker for the token with the driver login, under the pod's own name (so it may publish only that pod's report), and puts it in `/var/lib/pod-pool/dev-report/`, a folder of mode 700 made before the token is written: only root can read it, and the session's user cannot. The token is in no command line, output or log. The guard goes on without reporting when `cistore` or the token is missing. `cistore` joins the tailnet with the token's one-use key on the first report and keeps the connection for 12 hours, the token's life.

## The project file

TOML; every key is needed except `idle_ignore_children`, `[commands.update]`, `[[secret_files]]`, `[never_send]`, `[report]` (in which `cistore`, `status` and `usage` are optional) and `[needs_you]` (in which `binary` is optional); unknown keys are refused. A secret is never in the file, nor in the machine file: a secret file names an environment variable or a local file. The machine's keys (`ssh_key_file`, `pool_ssh_key_file`, `[pool]`, the broker and driver login of `[report]`) may be left out when the machine file holds them; a key in both files is refused. A project file that holds them all needs no machine file.

```toml
ssh_key_file      = "~/.ssh/dev-pod"   # the caller's own key; made (ed25519) when missing
pool_ssh_key_file = "~/.ssh/pool"      # the pool's key, for `up` only
work_user         = "worker"           # the session's user on the pod; never root
wait_minutes      = 10                 # how long `up` waits for a pod
idle_minutes      = 30
repos             = ["/home/worker/project"]      # the look reads each and all its worktrees
idle_ignore       = ["bash", "sshd", "my-harness"] # programs of the work user that are no work
idle_ignore_children = []                # those of idle_ignore whose own commands are no work either
setup_seconds     = 900
update_seconds    = 300

[commands]
setup = "git clone https://example.com/team/project.git project"   # as the work user, bash, in its home; optional: left out, the Factory sets the pod up (see "From `[commands] setup` to the hook")

[commands.update]                      # for --latest: one command for each harness it can bring up
claude = "my-harness update"

[[secret_files]]
env  = "PROJECT_TOKEN"                 # the caller's variable holding the text
file = "/home/worker/.secrets/token"   # mode 600, owned by the work user

[[secret_files]]                       # a local file in place of a variable (see "Secret files")
path = "login_env"                     # "~" and "{config}" (the user config folder) expanded, or a key of the machine file's [files]
keys = ["CLIENT_ID", "CLIENT_SECRET"]  # optional: send only these lines of an env-format file
rename = { CLIENT_ID = "APP_ID" }      # optional: a value sent under another name
set = { KEY_PATH = "/home/worker/.secrets/app.pem" }   # optional: lines that are no secret, added as they are
optional = true                        # optional: a missing or empty file is skipped with one line
file = "/home/worker/.secrets/logins.env"

[never_send]                           # optional: refused before a pod is rented
files = ["write-keys.env"]             # a secret file with this name
equal_to = [{ path = "login_env", key = "WRITE_KEY" }]   # a sent value equal to this key's value in this file

[pool]
url                      = "nats://broker.example:4222"
credentials_file         = "~/.config/pool/agent.json"     # request and release
monitor_credentials_file = "~/.config/pool/monitor.json"   # list

[report]                               # optional: without it the pod does not report
broker                  = "nats://box.example.ts.net:4222" # cistore's broker, as the pod reaches it (its tailnet name) and as this machine does
driver_credentials_file = "~/.config/cistore/driver.json"  # the login that may ask for tokens
kind                    = "dev-pod"                        # a kind of `cistore serve` that only reports (report_kinds)
cistore                 = "/usr/local/bin/cistore"         # optional: cistore on the pod (this is the default)
status                  = "git -C project log -1 --format='{\"head\":\"%h\"}'"   # optional: prints one JSON line; as the work user, 20 s at most
usage                   = "model-use usage"   # optional: prints one JSON line of kind usage; as the work user, 20 s at most; sent apart from the report

[progress]                             # optional, needs [report]: the plan's log notes the guard sends (see "Progress entries")
spool = "/home/worker/.spool/progress"

[needs_you]                            # optional, needs [report]: the pod's questions for the owner (see "What waits on the owner")
file            = "/home/worker/.config/needs-you/pod.toml"   # the pod's needs-you file
binary          = "/usr/local/bin/needs-you"                  # optional: this is the default
every_seconds   = 60                                           # at least 30
timeout_seconds = 120                                          # at least 90
keep_hours      = 12                                           # a pod with an unanswered question is kept this long idle; not below idle_minutes
```

### From `[commands] setup` to the hook

A project file with `[commands] setup` is brought up as before: the command runs as the work user, then the harness's update (with `--latest`, `commands.update` instead), then the workflow package where a clone's `factory.toml` has an `[agents]` table. When a clone also declares `[account.setup]` for Linux, `up` says in one note that the hook was not run.

Without the key the Factory sets the pod up itself, as the work user, in one `set-up` stage that has `setup_seconds` for everything, clones included (and for the `hooks` stage after it, which turns the git hooks on):

1. it clones each path of `repos`, in full, from `clone_from` (a repository name to `owner/name`, in the project's file) or, when that is left out, from the caller's own `origin` for the repository of that name; the first clone signs in with a read-only token for that one repository, sent as the command's input and never in a command line;
2. the harness's update (with `--latest`, the project's update instead);
3. the workflow package in each clone with an `[agents]` table (`fomo-agents` must be placeable: here a failure fails the stage, where it is a warning on the other route, because the hooks could not run);
4. the work user's git sign-in (the Factory's `plan credential` helper from the first clone that has `.fomo-bin/fomo`);
5. the harnesses' settings, for every clone of `repos`, with `/tmp` as the temp folder (`fomo-agents settings`);
6. each clone's `setup` hook, in the order of `repos`, as a process of its own in the clone with `FOMO_PLACE=pod` and no input.

A failed or timed-out stage removes the pod and names `set-up`, as before. The later package stage has nothing left to do and is skipped. A pod never reads a `[[targets]]` entry. `up` refuses before renting when a path in `repos` has no known address, when a read-only token cannot be made, and when a clone sits directly in the work user's home folder (which holds the logins): put it one level deeper, such as `/home/worker/work/<repo>`.

To move a made-up project, `notes`, whose file said

```toml
repos = ["/home/worker/notes"]
[commands]
setup = "git clone https://github.com/acme/notes.git notes && cd notes && npm ci"
```

change `repos` to `["/home/worker/work/notes"]`, add `clone_from = { notes = "acme/notes" }` unless the caller's own checkout is `notes`, delete `[commands] setup`, and put the rest in the product's own `factory.toml`:

```toml
[account.setup]
linux   = "npm ci"
windows = "npm ci"
```

The same hook sets up an account (`target setup`) and a pod; `FOMO_PLACE` tells it which.

## Secret files

A `[[secret_files]]` entry gives the text of one file on the pod (`file`, mode 600, owned by the work user, never on a command line). Its source is one of:

* `env`: the caller's environment variable, sent whole. An empty variable refuses `up`.
* `path`: a local file (`~` and `{config}` expanded; a bare word is a key of the machine file's `[files]`). `optional = true` skips a missing or empty file with one line (`up` prints it, and `--json` has it in `notes`). With `keys`, `rename` or `set`, or when another entry names the same `file`, the file is read as env format (`KEY=VALUE` lines, comments and blank lines left out) and only the lines of `keys` (all lines without it) are sent; `rename = {FROM = "TO"}` sends a line under another name with its text as written. A key that `keys` or `rename` names and the file lacks is refused, naming the key.
* `set = {KEY = "text"}`: a line that is no secret (for example a path on the pod), with or without a `path`.

Several entries with the same `file` merge into one pod file, their lines in the order of the entries (`set` lines in key order); a key sent twice to one file is refused, and an `env` entry cannot share its file.

`[never_send]` is held before anything is rented: `files` refuses a secret file by the name it is written with, its expanded path or its file name (case ignored); `equal_to` refuses a sent value (any line, a `set` value or a whole text) equal to the value of `key` in `path`, under whatever name it is sent (a listed file that is absent has nothing to equal). A refusal names the entry, the file and the keys, never a value.

## The machine file

`--machine F`, else `<user config folder>/efiongs-fomo/dev-pod.toml`, holds this machine's facts, so the project's file can be committed without them. A computer with a box file has it written by `ci-box dev-pod-settings`, its `[[targets]]` from the box file and its extra file (see "Making an account"). TOML; unknown keys are refused:

```toml
ssh_key_file      = "~/.ssh/dev-pod"   # the caller's key, made (readable by its user alone, on Windows too) when missing
pool_ssh_key_file = "~/.ssh/pool"
state_dir         = "~/dev-pod"        # the folder for the records of pods: <state_dir>/pods; default: the user config folder's dev-pod/pods
paid_key_file     = "~/.config/models/paid.env"   # the paid model key's file
paid_key_name     = "PAID_API_KEY"                # its name in that file
feed_dir          = "~/dev-pod/feeds"  # with [model_login]: the folder of the feed records the Monitor's renewals read
known_hosts_file  = "~/dev-pod/known_hosts"   # with [model_login]: where each pod's host key is pinned (any machine file with it pins, [model_login] or not)

[model_login]                          # absent: no model login is delivered
model = "gpt-example"                  # the OpenAI model the one tiny check question goes to
claude_token_file = "~/.config/models/claude.json"   # optional: a JSON file holding Claude's token (a path, or a key of [files])
claude_token_field = "token"           # its field; default token

[pool]                                 # as the project's [pool]
url = "nats://broker.example:4222"
credentials_file = "~/.config/pool/agent.json"
monitor_credentials_file = "~/.config/pool/monitor.json"

[report]                               # the broker and driver login of the project's [report]
broker = "nats://100.64.0.1:4222"
driver_credentials_file = "~/.config/cistore/driver.json"

[files]                                # names for local files, which secret files and never_send may use as a path
login_env = "~/.config/project/logins.env"
```

## The model logins

With `[model_login]` in the machine file, `up` delivers the model logins (the file also needs `feed_dir` and `known_hosts_file`):

* Before anything is rented, `up` asks the Monitor for the ChatGPT login over the broker (`models.login`, with the agents' login, an AGENT login) and chooses the route as `review` does: for an OpenCode pod the subscription when one tiny OpenAI answer (the `model` above) ends in `response.completed`; the paid key (`paid_key_file`, `paid_key_name`) only when the subscription is unavailable (no login, a 401 or the plan's limit) and the Monitor's paid-key switch is on; anything else refuses, naming OpenAI's code and message and never a token. A Claude pod asks OpenAI nothing and never gets the paid key.
* Claude's token is read from `claude_token_file` (never asked over the broker). When there is one and the project's file has `[session] model_file` (an absolute path on the pod), the file is made there, mode 600, with the line `CLAUDE_CODE_OAUTH_TOKEN=<token>` (and `OPENAI_API_KEY=<key>` on the paid route, which refuses without `model_file`). With `claude` a missing token, or no `model_file`, is refused before the pod is rented (naming the file or key, never a value); with another harness it is one line in the output.
* After the lease is confirmed and the pod recorded (outside the stages that undo the pod), `up` pins the pod's host key in `known_hosts_file` (and the `ssh` line it prints then holds the host to that file), places `pod-login` from the suite release (as `fomo-agents`, sha256 against the manifest), pushes the session's own ChatGPT login to it as the work user (the payload `{harness, access}` is the command's input, never an argument) and writes the feed record `<feed_dir>/dev_pod_feed-<pod>.json` (mode 600: `name`, `address`, `port`, `user`, `harness`, `key_file`, `known_hosts`, `receiver`), which the Monitor reads to renew the login every ten minutes; `drop` removes it. A paid-key pod has none; a Claude pod's says `opencode` too (older Monitors need a valid value; the receiver ignores it). A failed push after the pod was rented starts no session and keeps the pod: `up` exits 3 and prints the ssh line and the `drop` line. After a Claude Code session starts, it gets its OpenCode login: the database and a second push, named `opencode`, each failure one line.
* The guard counts `pod-login` (and what it runs) as no work, so the renewals never keep a pod up.

A key in both files is refused. A project file that holds every machine key (today's form) never reads the default machine file: `up` says so in one note, and `--machine` names a file to merge anyway (then a key in both is refused). A missing machine file is refused (naming it) only when the project's file lacks the machine's keys (or when `--machine` names a file that is missing); a project file of the form above with every key needs none. With no broker and driver login in the merged `[report]`, the pod does not report and `[needs_you]` and `[progress]` are skipped with one line, not refused.

## The session

With a `[session]` table in the project's file, `up` starts the agent session once the pod is up and its first logins are on it; without the table (or with `--no-session`) it starts none and prints the ssh line. `up --plan P` starts a session that orchestrates the plan `P` (a slug: lower-case letters, digits and hyphens); `up --quick-fix KEY --words W` one that makes the quick fix for the issue `KEY` (`ABC-123`, any case) with the owner's words `W`, quoted in the prompt. A plan that is no slug, a key that is not of that form and a quick fix without words are refused before anything is rented (exit 2). The pod's request and the session are named by the plan, or by the key in lower case.

```toml
[session]
model_file = "/home/agent/.config/model.env"   # where Claude's token (and the paid key) goes on the pod (see "The model logins")
note       = "Your own words for the session."  # appended to the first prompt, after a blank line
# command    = "/home/agent/bin/launcher"          # the project's own launcher, in place of the Factory's (below)
# prompt_file = "/home/agent/launcher/prompt.txt"  # where the first prompt goes for that command
```

* **The first prompt** is the Factory's ("Orchestrate the plan P", naming the Factory's orchestration skill, and what to do when the plan is In Review already; or the quick fix for KEY with the owner's words), then `note`. It is put on the pod as the command's input, never in a command line, at `~/.fomo/session-prompt.txt` (work user's home, mode 600), and the harness gets it as one argument: nothing the owner wrote is run by a shell.
* **The launcher** is an sh script, `fomo-session`, which `up` places at `/usr/local/bin/fomo-session` as root. `fomo-session HARNESS` starts in the clone (one of `repos`) whose `factory.toml` has `[dev_pod] config` naming the project's file (any clone with a `[dev_pod] config`, when `--config` gave the file), checks that the placed skills are there (else it stops with `fomo-agents install`), puts the pinned harnesses' folder (`/opt/agent-tools/bin`, when there) first on the path, writes the harness's name to `~/.fomo/session-harness` (a status line reads it) and starts the harness through `fomo-agents run HARNESS` with the first prompt and the needs-you format appended to the system prompt (Claude: `--permission-mode auto`, no question tool; OpenCode: `--standalone`, after its model list was checked for the model `fomo-agents model opencode` reports). The model file's `KEY=VALUE` lines are in the harness's environment and nowhere else: not in a hook's, never run as shell.
* **The product's hooks** are the `[account]` table of that clone's `factory.toml`, read through `fomo-agents hook` (a product with none is silent):

  ```toml
  [account.session_before]
  linux = "..."
  windows = "..."
  [account.session_after]
  linux = "..."
  windows = "..."
  [account.setup]          # run by the set-up of an account and of a pod, not by the launcher
  ```

  Each runs as its own process (`sh -c`, in the clone, `FOMO_PLACE=pod` in its environment (`target` on a target, below), no input): `session_before` before the harness, `session_after` once after it, whatever the harness's exit and also when the launcher gets HUP, INT or TERM (a closed tab, a dropped ssh): the harness is told to stop and `session_after` runs when it has. A hook that fails only warns on stderr and the session goes on. The launcher's exit is the harness's.
* **Where it runs**: where `hc` is on the caller's path, in Herdr: the pod as a machine (`hc machine add`, its name the last 32 characters of the pod's, over the ssh line with the host key held to `known_hosts_file`), and, where `herdr-app` is installed, a space and tab named for the plan (else `hc run`, which keeps it running unseen, and the output says why). Without `hc`, in a tmux session named for the plan on the pod, over the tool's own ssh, which is checked to stay up for 5 s; the output has the line that attaches. The host key is the one `up` pinned in `known_hosts_file`, so nothing asks; without that file ssh takes the first key it sees.
* **`[session] command`**: a project that still sets it has its own launcher started as `command HARNESS` in the first of `repos`, with the first prompt at `prompt_file` (the Factory's place when unset); the Factory's launcher is not placed. It works until the project drops the key.
* A failure to start (no clone names the file, an upload or the start itself) keeps the pod, as a failed login does: exit 3 with the cause, the ssh line and the drop line.
* **Herdr's machines**: `up` and `list` make Herdr forget the machines of dev pods this machine kept a record of that the pool no longer lists and Herdr cannot reach (a pool that does not answer forgets none; the pod just brought up is never one); `drop` forgets its own once the pod is removed. A missing `hc` or machine is no failure; another failure is one line.

## Targets

A **target** is an ssh machine that is no pool pod: an account the Factory runs sessions in, on Linux or Windows. It is a `[[targets]]` entry of the machine file, and only there (a project file with one is refused, and a pool pod never reads a target: a login a product keeps for its own account reaches no pod). A target has no lease, no guard and no idle removal (the guard is sh and Linux's, and a target is not rented): nothing here ends it or looks for unpushed work.

```toml
[[targets]]
name      = "account"
address   = "10.0.0.7"
port      = 22
user      = "worker"
key_file  = "~/.ssh/account"        # the private key that logs in; ssh_key_file when left out, else keys/<target> in the Factory's machine folder
host_key  = "ssh-ed25519 AAAA..."   # the target's host key: a login that meets another is refused before anything is sent
os        = "windows"               # or "linux"
folder    = 'C:\fomo'               # where the Factory's files go: launcher, prompts, model.env, bin\pod-login.exe
path_first = ['C:\tools\bin']       # put first on the launcher's path: the target's pinned harnesses (fomo-agents must be on the path)
products  = { "repo" = 'C:\work\repo' }   # each product's clone on the target, used as it is; a product not here is <folder>\<repo>
[[targets.secret_files]]            # as the project's [[secret_files]]; goes to this target only, its file a path on the target
env  = "ACCOUNT_LOGIN"
file = 'C:\fomo\login.env'
```

The machine file needs `known_hosts_file` (the target's host key is pinned there for the ssh line and the Monitor). Windows runs PowerShell 7 (`pwsh`): every command is one `pwsh -NoProfile -NonInteractive -OutputFormat Text -EncodedCommand ...`, which works whether ssh's shell is cmd.exe or PowerShell. Paths on a Windows target have a drive, no `..`, none of `" % < > | * ?` and no trailing slash. The ssh server is the Windows OpenSSH service (port 22), never the one Git for Windows ships.

* `dev-pod target login --target T --harness H` delivers what `up` does: the project's secret files (to a Linux target at their pod paths; a Windows target gets the target's own only, with one line saying so), the target's own secret files, the model file `<folder>/model.env` (Claude's token; mode 600 on Linux, and on Windows an access list of the target's user alone, set before the first byte is written), `pod-login` for the target's system from the suite release (sha256 against the manifest; Windows is amd64), the session's ChatGPT login pushed through it, and the feed record `<feed_dir>/dev_pod_feed-<target>.json` with the pods' fields and `"local": true` (the pool never deletes it), naming the target's own known-hosts file, so the Monitor renews it. The paid-key route is refused for a target, before anything is sent. A secret is only ever a command's input.
* `dev-pod target session --target T --harness H (--plan P | --quick-fix KEY --words W)` prepares the session itself, then places the Factory's launcher (`fomo-session` in sh on Linux, `fomo-session.ps1` on Windows) and the first prompt (`<folder>/prompts/<name>.txt`, the command's input), and opens a Herdr tab running ssh to the launcher (where `herdr-app` is missing, it prints the line to run). The line holds paths and names only: no prompt text, no secret, no token. Each step below is refused before the next and before the tab opens, and a refusal leaves no worktree, token, launcher or prompt that the step before it had not already made:
  1. **The login.** Claude: a non-empty `CLAUDE_CODE_OAUTH_TOKEN=` line in `<folder>/model.env`. OpenCode: `pod-login has opencode` on the target, which prints `present` or `missing` from OpenCode's own store (its active `openai` credential), never a value; an older `pod-login` without the command counts as missing. A missing login is refused naming the harness and the line to run, `dev-pod target login --target T --harness H`. Nothing is checked when the project's file has no `[model_login]`, or with `--progress-token`.
  2. **The worktree**, for `--plan` without `--cwd`: the worktree git lists in the clone of the plan's product for the branch `wip/<plan>` is used as it is; with none, the clone's own `.fomo-bin/fomo plan new <plan>` makes it (15 minutes at most), and the command stops with `plan new`'s own words when it refuses. A listed worktree whose folder is gone is refused, naming `git worktree prune`. One line says which: `worktree: made <path>` or `worktree: carrying on in <path>`. A quick fix makes none: it starts in the clone. The worktree is in the clone of the plan's product (the repository the command is run from), so for a plan of another repository give `--cwd`.
  3. **The workflow package**, when the worktree has no `.fomo`: `fomo-agents install` as `target setup` runs it, when the worktree's `factory.toml` has an `[agents]` table; with no `.fomo` and no such table the command refuses, since the launcher could not start there. (A refusal here leaves the worktree made.)
  4. **The token**, without `--progress-token`: a job `factory-<name>-<hex time>` (one for each launch) of `[report] kind` is asked from the broker with the driver login on the caller's side and put at `<folder>/tokens/<job>.json`, as a command's input (mode 600 on Linux; on Windows an access list of the target's user alone). The launcher gets `--report`, so `model-use report` reports the session's model use with it and the launcher deletes the file at the end (below). When none can be made (no `[report]` table, the broker refuses, the upload fails) one `note: no progress token was made ...` line says so and the session starts with no reports. A launch that made one also deletes `factory-*.json` files in that folder older than 12 hours (left by a launcher that was killed), best effort. The token is in no command line, line or message.
  * `--product repo[:root]` is repeatable and defaults to the plan's product, the repository the plan's worktree (the working folder) belongs to, named by its `origin` remote (the last part of the URL, without `.git`; with no origin, the repository folder's name). A product is a root folder in a repository; only the repository root, `.`, is taken for now: any other root is refused before anything is sent (roots other than `.` wait for monorepo support). Each product's clone is the `products` entry of its repository, else `<folder>/<repo>` (`<folder>\<repo>` on Windows). The plan's product with no folder there is refused before anything is placed; another missing product is one warning and is skipped.
  * `--cwd PATH` is the folder on the target the harness starts in (default: the plan's worktree, else for a quick fix the plan's product's clone); with it no worktree is made. `--progress-token FILE` is a file on the target that the launcher exports as `FOMO_PROGRESS_TOKEN_FILE`; with it the caller does its own reporting: no login is checked, no token is made and no reporter starts (the launcher gets no `--report`), so a product's own hook keeps working. A product hook that starts its own reporter must stop doing so before the command is used without `--progress-token`, or the session's model use is reported twice.
* **The launcher** puts the target's `path_first` folders first on the path, and before them the Factory's own tools folders of the target (`<folder>/tools/bin`, `tools/npm` (`tools/npm/bin` on Linux) and `tools/node24` (`tools/node24/bin` on Linux): the pinned programs, Claude Code and OpenCode, Node), so a machine file need not name them and a copy of a harness elsewhere never wins. It sets `TEMP` and `TMP` (Windows: `<folder>\tmp`), loads `model.env` into the harness's environment only, appends the needs-you format to the system prompt, checks OpenCode's model list, then runs the hooks and the harness through `fomo-agents run`. It takes `HARNESS --prompt-file F --product NAME=DIR... --cwd D [--progress-token F] [--report]` (Windows: `HARNESS -PromptFile F -Products "NAME=DIR|NAME=DIR" -Cwd D [-ProgressToken F] [-Report]`). With `--report` and a token file it starts `model-use report` before `session_before`, holding its input open in the launcher alone, so the reporter ends with the launcher however that ends; after `session_after` it closes the input, waits at most 60 seconds for the last report (idle and final) and deletes the token file. A missing or failing `model-use` is one line and the session goes on.
* **The hooks** are each product's `factory.toml` at its root, in its clone on the target, with `windows` (PowerShell) and `linux` (sh) commands (the table is in "The session"; `plan` and `fomo-agents` read the file as before). `session_before` runs in each product's clone, in the order the products were given, before the harness starts, as a process of its own with `FOMO_PLACE=target`: a drive it maps holds for that logon; an environment variable it sets does not reach the harness. A failing hook, and a hook declared for the other system only, is one warning line, and the harness still starts; a product with no `session_before` at all is silent. `session_after` runs the same way when the harness exits, whatever its exit, in the reverse order. On Windows a `try`/`finally` runs it after a failing harness and Ctrl-C; **a console window closed by hand ends the launcher with no chance to run it**. The `setup` hook is declared beside them and run by `target setup`, not by the launcher.
* **The git hooks**: after every setup hook, `target setup` runs `<clone>/.fomo-bin/fomo hooks on <clone>` for each clone whose `factory.toml` has a `[hooks]` table, and `up` does the same on a pod ([hooks](../hooks/README.md)). A refusal fails that product, or removes the pod.
* **Where a clone comes from, and the products' order**: `clone_from = { "repo" = "owner/name" }` in a `[[targets]]` entry, and at the top of the project's file, names the GitHub address a missing clone of that repository is made from; left out, the caller's own `origin` is used for the repository it names. Any other form is refused by name. A target's products have one fixed order, by name, wherever the Factory takes them all; the first product is the first of them.
* `dev-pod target setup --target T [--product repo[:root]]... [--pod-tools DIR]` sets the account up from nothing, changing only what differs: the check of the account, the installs, the clones, `fomo-agents install` in each clone whose `factory.toml` has an `[agents]` table, the git sign-in, the logins, the harness settings, then each product's `setup` hook, in that order. With no `--product` it takes every product of the target's entry; the settings and the sign-in always cover every product of the entry that has a clone, so a run for one product leaves the others' as they were. It prints one line for each change, then the number of changes or `nothing changed`; the logins and the hooks run every time and are not counted.
  * Refused before anything is sent: an unknown target, a root other than `.`, a changed host key. A product named with `--product` that the entry's `products` does not list is cloned in `<folder>/<repo>` (`<folder>\<repo>` on Windows), with no change to the machine file; a listed product keeps its folder. Refused before anything is changed: PowerShell 7 (Windows) or git missing, each named; a missing clone with no address (`clone_from` of the entry, of the project's file, else the caller's own `origin` when the caller stands in the repository the folder names); and an install due while a Claude Code or OpenCode program of the account's user runs (Linux reads `/proc`; Windows lists the processes with `Get-Process` and keeps those whose path it can read, which a standard user can do only for its own: no administrator, no WMI, no `tasklist`, which an ssh logon is refused; an elevated logon keeps those it owns), named. A listing that fails refuses too, naming the cause, named. With nothing due, a running session stops nothing. A failed install stops the command.
  * Logins: `target login` for OpenCode, which also sends Claude's token. When the ChatGPT route is refused, the login for Claude Code is made instead, so the secret files and the token still go. A refused ChatGPT login or a missing Claude token is named at the end.
  * A product's `setup` hook (`fomo-agents hook setup`) runs in its clone as a process of its own with `FOMO_PLACE=target`, no input, the launcher's path (and on Windows its temp folder), its output shown as it comes, and is stopped with all it started after 2 hours (`timeout` on Linux; `taskkill /T` on Windows). A clone or hook that fails stops that product only; the end names each failed product (with the end of a hook's output) or login, exit 3.
* **The parts of an account's set-up** (`internal/devpod/target`; `target setup` puts them in order, below): the pinned installs, the clones and the git sign-in.
  * The pin file (`internal/devpod/pins/pins.toml`, built into the program) holds the version of Node, Claude Code, OpenCode, rg, fd, jq and gitleaks and the publisher's sha256 of each download for `windows-amd64` and `linux-amd64`; raising a tool is a change to that file and a release. An archive is downloaded on the caller's side, checked, uploaded and unpacked under `<folder>/tools` (`node24`, `npm` as npm's prefix, `bin`); Claude Code and OpenCode come from npm at their exact version. `fomo-agents`, `needs-you`, `model-use` and `cistore` (which `progress` sends a session's note through) for the target's system come from the suite's release (or `--pod-tools`), checked against its manifest, into `<folder>/tools/bin`. A tool already at its pin is not downloaded, and a wrong checksum uploads nothing. A Linux target that is not `x86_64` is refused: the pins hold no other build. The needs-you client's own file is `<folder>/needs-you.toml` (a source label and a state folder, no broker). Last, each harness is run as the launcher would find it: another version than its pin, or a program from outside `<folder>/tools`, stops the set-up.
  * A clone is made from a read-only token for that one repository, made on the caller's side from the App's settings and sent as the command's input (an App that is not the identity's own, or settings that cannot be read, stop the clone; with no App set the clone is anonymous, with one `note: clones are anonymous: ...` line saying why, and a new clone then asks no credential helper of the machine); it is in no command line, output or git configuration. An existing clone whose address is known is fetched with the same token (the account's git sign-in cannot answer before the product's `setup` hook has run) only when its `origin` is that repository on that host (https or ssh form); otherwise it is left as it is and the line names the origin. One with no known address, and any fetch without a token, uses the account's own helper. It is moved forward only on its default branch with no local change; otherwise it is left as it is and one line says why ("commits origin does not" only when it has such commits; any other failure to move it forward fails the product).
  * The git sign-in is the account's global configuration: an empty `credential.https://github.com.helper` line (it replaces the machine's helper), then `plan credential` from the first product's clone that has `.fomo-bin/fomo`, and `credential.useHttpPath`; never a commit identity. It is written the same whichever products a run names. The helper answers once a product's hook has written the App's settings in that clone: a hook cannot use it before.
  * A Windows script too long for one `cmd.exe` command line (8,191 characters, encoding included) is sent to the target as a file first.

## Making an account

An account is made once, by its owner, and then `dev-pod target setup` sets it up from the caller's side. The Factory ships the one command that makes a Windows account; a Linux account is a few commands of the system's own.

### A Windows account, from start to end

1. On the Windows machine, as the person who will run the sessions' commands: PowerShell 7 (`pwsh`), git and the OpenSSH server (Settings > System > Optional features > OpenSSH Server) are installed. The account needs the first two; the script needs the third and says so by name when it is missing.
2. Open an administrator prompt (Run as administrator) in PowerShell 7 and look first, which needs no administrator and changes nothing:

   ```
   dev-pod target new-account --user worker --folder C:\fomo --dry-run
   ```

   It names every part: the ssh server, the caller's key for the account, the standard user, its hiding from the sign-in screen, its profile, its `authorized_keys`, the work folder and its rights, the Defender exclusion, and the ssh login that ends the run. The same line without `--dry-run`, in the administrator prompt, makes what is missing. `--exclude-defender` also excludes the work folder from Defender's scans (recommended: builds and tests run much slower scanned).
3. The command does, for each part, only what is missing, so a rerun is safe:
   * the ssh server running and set to start with Windows (not installed: a line in the dry run, a stop in a real run);
   * the caller's ed25519 key for the account, with no passphrase, as `keys\<user>` (and its `.pub`) in the Factory's machine folder (`%LOCALAPPDATA%\efiongs-fomo`), readable by the caller alone; the entry names it as `key_file`;
   * the account: a standard user (a member of Users, never of Administrators: an existing account in that group is refused by name before anything changes) with a long random password that is never shown or stored (sessions log in by key only), hidden from the sign-in screen, and its profile, made by one hidden sign-in;
   * the key's public half in the account's `.ssh\authorized_keys`, with rights for the account, SYSTEM and Administrators only;
   * the work folder `--folder`: full rights for the account, SYSTEM and Administrators, read for the caller, nothing inherited; a folder that already exists is left as it is;
   * an ssh login as the account (`whoami`) as the last check.
   It changes no rights on a folder or file it did not make, and removes nothing.
4. It ends by printing the `[[targets]]` entry for the machine file: the machine's name, the ssh port, the key file, the ssh server's own host key (the public half of its ed25519 key, read on the machine itself: a target is never trusted at first sight) and the work folder, with no secret. Add it to the machine file (see "The machine file"; the file also needs `known_hosts_file`). On a computer whose machine file `ci-box dev-pod-settings` writes, put it in the box file instead, as `[[dev_pod.targets]]` (its secret files as `[[dev_pod.targets.secret_files]]`): the next write replaces the machine file, and a project's extra file then adds only its own secret files, in a `[[targets]]` entry with that `name` and nothing else. In either place add `products = { "repo" = '<folder>\repo' }` and, where the project is not the caller's own checkout, `clone_from`.
5. From the caller's side: `dev-pod target setup --target worker`, then `dev-pod target login --target worker --harness claude`.

To move an account whose tools and clones were put there another way to `target setup`: add its `[[targets]]` entry as in step 4 (its `products` folders are the clones it has), run `dev-pod target setup --target T`. A tool already at its pin and a clone already there are left as they are (a clone is moved forward only on its default branch with no local change), `fomo-agents settings` writes the harness settings, and each product's `setup` hook runs; a rerun that has nothing to do says `nothing changed`. Its old set-up scripts then have nothing left to do.

To remove a Windows account, use Windows' own way, in an administrator prompt, in this order. `new-account` removes nothing.

1. `Disable-LocalUser -Name <user>`, then stop its processes (`Get-Process -IncludeUserName` shows them).
2. The work folder holds files only the account may open (its tools, keys and settings), so even an administrator must take them first: `takeown /F <folder> /R /A /D Y`, `icacls <folder> /reset /T /C /Q`, then `Remove-Item -Recurse -Force <folder>`.
3. The sign-in screen's hiding line: `Remove-ItemProperty -Path 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Winlogon\SpecialAccounts\UserList' -Name <user>`; the Defender exclusion, if made: `Remove-MpPreference -ExclusionPath <folder>`.
4. The profile, once Windows has let go of its registry (`Test-Path Registry::HKEY_USERS\<SID>` is false; after an ssh logon that can take until the next restart): `Get-CimInstance Win32_UserProfile | Where-Object SID -eq <SID> | Remove-CimInstance`. Then `Remove-LocalUser -Name <user>`.
5. On the calling machine, the entry's `key_file` and its `.pub`, then the entry itself; no administrator needed.

### A Linux account

`target new-account` is for Windows; on another system it names this section and changes nothing. The steps, as an administrator of the machine (it must be x86_64: the pins hold no other build):

1. Install git, `tar`, `gzip` and an ssh server (`openssh-server`), and make sure it runs.
2. Make the user, a standard one with no sudo rights and no password: `sudo useradd --create-home --shell /bin/sh worker; sudo passwd --lock worker`.
3. Make the work folder and give it to the user: `sudo install -d -o worker -g worker -m 700 /opt/fomo`.
4. Put the caller's public key (the `ssh_key_file` of the machine file with `.pub`, made by `dev-pod` when missing) in the user's `~/.ssh/authorized_keys`: `sudo install -d -o worker -g worker -m 700 /home/worker/.ssh`, then write the line to `/home/worker/.ssh/authorized_keys` with owner `worker` and mode 600.
5. Read the host key on the machine itself: `cut -d' ' -f1,2 /etc/ssh/ssh_host_ed25519_key.pub` gives the `host_key` line.
6. Add the entry to the machine file with `os = "linux"`, `user = "worker"`, `folder = "/opt/fomo"`, the address and port of the machine and that host key, then run `dev-pod target setup --target worker` as above.
