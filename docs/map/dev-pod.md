---
paths:
  - cmd/dev-pod
  - internal/toolrelease
  - internal/devpod
  - internal/interrupt
---
# dev-pod

## What it is
Brings up, lists and drops a dev pod: a machine [pod-pool](pod-pool.md) rents for one agent session and keeps until it is dropped, idle with everything pushed, or at the pool's age cap. SSH is built in (`internal/podssh`), so no OpenSSH is needed. Every key of its two TOML files is required unless the README says otherwise; unknown keys are refused. `[commands] setup` is optional; `clone_from` (a repository name to `owner/name`) is optional in a `[[targets]]` entry and in the project's file, and a target's products have one fixed order, by name (`Target.ProductOrder`). The project's file (`--config`, found from the nearest `factory.toml`'s `[dev_pod] config`) holds what is committed; the machine file (`--machine`, in the user's config folder) holds this machine's facts: pool, keys, report broker, folders for pod records, feed records and known hosts, model-login settings and `[[targets]]`. A key in both is refused, and a project file holding every machine key skips the default machine file with a note (only `--machine` merges it). Full flags, file keys and the report format: `cmd/dev-pod/README.md`.

* `up (--plan P | --quick-fix KEY --words W) --harness claude|pi|opencode [--no-session] [--idle-minutes N] [--gpu] [--latest] [--asked-by BY] [--asked-for WHAT] [--json]`: stages `grant`, `login`, `keys`, `secrets`, `set-up`, `update`, the workflow package, `usage`, `report`, `guard`, `confirm`, `record` (`internal/devpod/up.go`). A failure at any stage after the grant, or an interrupt, removes the pod and names the stage.
* The delivery phase, after `record` and outside the stages that undo the pod (`delivery.go`, `internal/devpod/session`): with a `[model_login]` table it pins the pod's host key, places [pod-login](pod-login.md), pushes the session's ChatGPT login to it, writes the feed record the Monitor renews from and puts Claude's token in the project's `[session] model_file`; with a `[session]` table it then places the Factory's launcher (`fomo-session`) and starts the session in Herdr (through `hc`) or tmux on the pod. A failure here keeps the pod, exits 3 and prints its ssh and `drop` lines (`--json`: the result object with `error`, on stdout).
* Before renting, `up` refuses what it can know: a secret file the project's never-send list names, a bad plan, key or words, a model-login route that is refused (subscription unavailable and no paid key allowed), and, for `claude` with `[model_login]`, a missing Claude token or `[session] model_file`.
* `drop NAME [--force] [--json]`: looks on the pod for unpushed work (uncommitted files, stashes, commits no remote-tracking branch holds, in every worktree of each repository) and refuses with exit 1 on any, on a look that failed and on a pod that does not answer; then releases the pod with removal and deletes its feed record. `--force` skips the look. `--json` names the pod and the refusal (`unpushed`, `look_failed`, `no_answer`).
* `target login|session --target T`: the same delivery and a session on a `[[targets]]` machine (an ssh account, Linux or Windows) that is no pool pod: no lease, guard or idle removal. Linux runs the launcher in sh, Windows in PowerShell 7 (`fomosession.ps1`); each product's `factory.toml` `[account]` hooks (`session_before`, `session_after`) run around the harness with `FOMO_PLACE` set to `pod` or `target` (`internal/accounthooks`, read through [fomo-agents](fomo-agents.md)). The default product is the plan's repository named by its `origin` remote (folder name when none).
* `target session` prepares before the tab opens, in order, each refusal before it (`internal/devpod/target/prepare.go`): the harness's login (Claude's line in `model.env`; `pod-login has pi|opencode`; only with `[model_login]`), the plan's worktree (git's list for `wip/<plan>` in the clone, else the clone's `fomo plan new`), the workflow package (`fomo-agents install` where `.fomo` is missing) and a progress token (`factory-<name>-<hex>` from the `[report]` kind, 12 hours, in a file under `<folder>/tokens`). A quick fix gets a token and no worktree. A failed token is one line and the session starts without reports. `--progress-token` (the caller reports for itself, no login check) and `--cwd` (no worktree) skip their parts.
* The launcher takes `--report`/`-Report`: it alone holds the input of `model-use report` ([model-use](model-use.md)), so the reporter's last report goes when the launcher ends. `target setup` places `model-use` with the other tools.
* `target setup --target T [--product repo[:root]]... [--pod-tools DIR]` (`internal/devpod/target/setup.go`): makes an account ready, product by product: the general installs pinned with their sha256 in `internal/devpod/pins/pins.toml` (a raise is a Factory release; pods keep their image's versions), the Factory's tools, one clone for each product, the git sign-in, the logins, the harnesses' settings (`fomo-agents settings`) and each product's `[account.setup]` hook with `FOMO_PLACE=target`. A rerun prints each change or "nothing changed". A failed hook leaves the other products set up and exits 3 naming it. An install that is due while a Claude Code or OpenCode session of the account runs is refused before any change.
* `target new-account --user U --folder F [--exclude-defender] [--dry-run]` (`internal/devpod/newaccount`): runs the embedded PowerShell 7 script that makes a Windows account; the owner pastes it once in an administrator prompt. It removes nothing: the README's "Making an account" has the removal, which is Windows' own commands.
* A project file with no `[commands] setup` is set up by the same hooks on a pod (`internal/devpod/hooked.go`; `cmd/dev-pod/README.md`, "From `[commands] setup` to the hook"); with the key, `up` runs it as before.
* `list [--json]`: each dev pod with its plan, age, price, cost, working or idle, and whether anything is unpushed.
* The idle guard (`internal/devpod/guard`): POSIX shell scripts that run on the pod as root, started by `up`. It clears the pod's lease marker when the work user's programs have been idle for `idle_minutes` and nothing is unpushed; the pool's watchdog then removes the pod. It also sends a state report every minute through `cistore report`, and runs the pod's `needs-you sync` (`[needs_you]`) and sends progress entries (`[progress]`) when the project's file asks: the files `progress append` ([cistore](cistore.md)) writes in the `[progress] spool` folder, each scanned with gitleaks and sent through the session; the pod holds no bucket key.
* `up --pod-tools DIR` (and `target login --pod-tools DIR`) places `pod-login`, `fomo-agents` and `model-use` from `DIR/<tool>` (linux-amd64; `pod-login.exe` for a Windows target) when the file exists, with a note naming its sha256; without it the suite release is the only source. For testing a build before its release.
* After the set-up, `up` downloads `fomo-agents` from the release of the suite it was built from, checks its sha256 against that release's `manifest.json` (the download, its check and the `--pod-tools` lookup are `internal/toolrelease`, shared with `review`), and runs `install` in each repository whose `factory.toml` has an `[agents]` table ([fomo-agents](fomo-agents.md)). A local build, a release without the binary or a failed check places nothing and `up` warns.
* The `usage` stage, after the agents stage, places `/usr/local/bin/model-use` on every pod from the suite release after a sha256 check ([model-use](model-use.md)). Any failure (local build, bad sha256, `uname`, download, upload, chmod) is a warning only and the pod comes up without it; an `aarch64` pod gets none.
* The optional `[report] usage` command is run by the guard as the work user, under the status time limit and killed with its children: at the first step, then at most every 10 minutes. Its output goes through `cistore report` only when its first line changed, and once more, unconditionally, when the pod is removed. Only one JSON object of kind `usage` within 8192 bytes, from a command that exited 0, is sent, so it never replaces the pod's last `dev` report ([cistore](cistore.md)). A hung report send does not block the removing send.
* `internal/devpod/callerkey`: the caller's own ssh key, made when missing by the shared private-file writer (`internal/privatefile`, [ci-box](ci-box.md)): staged with its rights before the key is written, readable by its user alone on every system, never written over a key that appeared since the read.
* `internal/interrupt`: the context a command runs under; it ends on interrupt, SIGTERM or SIGHUP, so a lease is released before the process goes. Also used by `review`.

## Runs on
The caller's machine (Windows, macOS or Linux). The guard and the look run on the pod (Linux with `sh`, `git`, `timeout`, `setpriv`, `getent`, `bash` and an SSH server; `jq` and `cistore` for reports). A target runs the launcher and `pod-login` only: Linux, or Windows with PowerShell 7.

## Used by
A session or a daemon that wants a pod for an agent, or a session in a target account. The pod's session runs `fomo-agents run` through the launcher. The Monitor renews each login `up` delivered, from its feed record.

## Touches
The pool's broker (a lease for one pod) and, with `[model_login]`, the Monitor's `models.login` over it with the agents' login ([review](review.md), `internal/modellogin`; no broker-config change was needed); the pod over SSH as root and as the work user, [cistore](cistore.md) (`token` from the driver login at `up`; `report` and `progress` on the pod), [needs-you](needs-you.md), [pod-login](pod-login.md) and [fomo-agents](fomo-agents.md) (placed on the pod, and called by the launcher), [model-use](model-use.md) (`report`, started by the launcher on a target), the GitHub App's settings (a read-only token for one repository, for the first clone), `hc` and `herdr-app` on the caller's path, tmux on the pod, and local records: one per pod in `<state_dir>/pods` (default: the user's config folder's `dev-pod/pods`; address and host key, no secret), the feed records in `feed_dir`, and the pinned hosts in `known_hosts_file`. `internal/review/scrub` removes secrets from every message ([review](review.md)).

## Gotchas
* The lease is confirmed (the one renew) as the last stage, once the guard runs; the pool ends a lease nobody confirmed after its first `lease_minutes`, so the whole set-up must fit in that time, and an `up` that is killed leaves no pod.
* The pool alone never removes an idle dev pod: the guard does, and the age cap is the hard limit whatever the pod holds.
* The look needs each repository to be a full clone: in a single-branch clone a branch pushed under another name leaves no remote-tracking branch, so its commits count as unpushed.
* A look that fails or times out reports "can't tell" (`unpushed` null), never "pushed", and never lets the guard clear the marker.
* The guard counts a program as work when it is new, its CPU time has risen, or its `/proc` stat cannot be read; programs in `idle_ignore` are no work, and `idle_ignore_children` also leaves out the commands they run.
* The pod's machine type picks the release asset: `x86_64` is `linux-amd64`, `aarch64` is `linux-arm64`, and the release builds only `linux-amd64`, so an `aarch64` pod gets no package and `up` warns.
* The pod never holds a bucket key. A report goes through `cistore` as root with the job token `up` puts in a mode-700 folder; the work user cannot read it.
* A pod without `[report]`, or whose token was refused, is brought up all the same and `up` says it will not report.
* A hung look, status command, usage command or send delays no removal: each runs in turn with the idle check under a time limit and is killed with everything it started.
* Exit codes: 0 done, 1 `drop` refused, 2 usage (a bad plan, key or words too), 3 anything else (no pod, a failed stage, no pool answer, a failed delivery after the pod was kept).
* The Monitor reads the feed record from outside this repository: its field names and the file name `dev_pod_feed-<name>.json` stay, and a new field is optional (`local`, targets only).
* No `[session]` table, or a pod no clone's `[dev_pod] config` names, starts no session and the pod is kept.
* The launcher runs `session_after` once on INT, HUP or TERM, with no kill timeout; a Windows console window closed by hand gives it no chance to run.
* A Windows target has no guard and no lease: nothing ends it or looks for unpushed work. Its session gets only the target's own secret files; the paid-key route is refused for a target.
* A server with several host keys (a Windows OpenSSH service) shows the one the client prefers, so `podssh` asks for the pinned key's algorithm; a port-22 target is pinned by its bare name.
* Herdr's machines and records for dev pods that are gone are forgotten by `up` and `list` only when the pool answers and the record is over 10 minutes old: the pool lags a new rental.
* `--pod-tools DIR` is for a build not yet released; a missing or empty folder is refused before renting.
* `target setup` makes the clone's read-only token from the GitHub App settings of the folder it runs in; with none, a new clone is anonymous (said once, the machine's credential helpers reset) and a private repository fails, while an existing clone keeps the account's own helper. With a token, an existing clone is fetched on a rerun only when its origin is the requested repository on the requested host, because the account's own sign-in answers only once the product's hook has written its settings; any other clone is left as it is. A failed merge counts as local work only when the clone has commits of its own; otherwise the product fails.
* Over ssh a standard Windows user is refused `tasklist` and WMI; the running-session check lists with `Get-Process`, and a listing that fails refuses the install.
* `new-account`'s dry run without administrator cannot read the ssh host key file and skips it; only the real run prints the entry.
* `new-account` refuses a name that is already an Administrators member before any change, and makes the sign-in screen's `UserList` key only when it is missing: creating it over the existing key wiped other accounts' hiding values.
* Removing a Windows account: its profile cannot go while `HKEY_USERS\<SID>` is loaded, which after an ssh logon often lasts until a restart.

* A launcher ended by its ssh connection (closed tab, ended ssh process) sends no last report, because Windows' ssh service ends the reporter with it: the last minute's report is lost, no process is left, and a reader of the reports sees the account go stale. A Linux target was not tried live.

## Avoid
* A secret in the project file or the machine file: a secret file names an environment variable or a local path, never the text.
* A work user of `root`.

## Removed
The npm package `opencode-ai` (OpenCode 1): the pins install `@opencode/cli` (OpenCode 2).

## Quality
* **Invariants:**
  * The guard sends usage only when it is one JSON object of kind `usage` within 8 KB, so it never replaces the pod's last report (FOMO-124).
  * A usage run and send are time-limited, killed with their children, and delay no removal (FOMO-124).
  * `up` never fails because of model-use (FOMO-124).
  * A model login, paid key or progress token reaches a pod or target only as a command's input or a file only its user can read, never in a command line or output.
