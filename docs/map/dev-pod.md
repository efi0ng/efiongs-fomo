---
paths:
  - cmd/dev-pod
  - internal/devpod
  - internal/interrupt
---
# dev-pod

## What it is
Brings up, lists and drops a dev pod: a machine [pod-pool](pod-pool.md) rents for one agent session and keeps until it is dropped, idle with everything pushed, or at the pool's age cap. SSH is built in (`internal/podssh`), so no OpenSSH is needed. Every key of its TOML file (`--config`) is required unless the README says otherwise; unknown keys are refused. Full flags, file keys and the report format: `cmd/dev-pod/README.md`.

* `up --plan P --harness claude|pi|opencode [--gpu] [--latest] [--asked-by BY] [--asked-for WHAT] [--json]`: stages `grant`, `login`, `keys`, `secrets`, `set-up`, `update`, the workflow package, `usage`, `report`, `guard`, `confirm`, `record` (`internal/devpod/up.go`). A failure at any stage after the grant, or an interrupt, removes the pod and names the stage.
* `drop NAME [--force]`: looks on the pod for unpushed work (uncommitted files, stashes, commits no remote-tracking branch holds, in every worktree of each repository) and refuses with exit 1 on any, on a look that failed and on a pod that does not answer; then releases the pod with removal. `--force` skips the look.
* `list [--json]`: each dev pod with its plan, age, price, cost, working or idle, and whether anything is unpushed.
* The idle guard (`internal/devpod/guard`): POSIX shell scripts that run on the pod as root, started by `up`. It clears the pod's lease marker when the work user's programs have been idle for `idle_minutes` and nothing is unpushed; the pool's watchdog then removes the pod. It also sends a state report every minute through `cistore report`, and runs the pod's `needs-you sync` (`[needs_you]`) and sends progress entries (`[progress]`) when the project's file asks.
* `up --pod-tools DIR` (and `target login --pod-tools DIR`) places `pod-login`, `fomo-agents` and `model-use` from `DIR/<tool>` (linux-amd64; `pod-login.exe` for a Windows target) when the file exists, with a note naming its sha256; without it the suite release is the only source. For testing a build before its release.
* After the set-up, `up` downloads `fomo-agents` from the release of the suite it was built from, checks its sha256 against that release's `manifest.json`, and runs `install` in each repository whose `factory.toml` has an `[agents]` table ([fomo-agents](fomo-agents.md)). A local build, a release without the binary or a failed check places nothing and `up` warns.
* The `usage` stage, after the agents stage, places `/usr/local/bin/model-use` on every pod from the suite release after a sha256 check ([model-use](model-use.md)). Any failure (local build, bad sha256, `uname`, download, upload, chmod) is a warning only and the pod comes up without it; an `aarch64` pod gets none.
* The optional `[report] usage` command is run by the guard as the work user, under the status time limit and killed with its children: at the first step, then at most every 10 minutes. Its output goes through `cistore report` only when its first line changed, and once more, unconditionally, when the pod is removed. Only one JSON object of kind `usage` within 8192 bytes, from a command that exited 0, is sent, so it never replaces the pod's last `dev` report ([cistore](cistore.md)). A hung report send does not block the removing send.
* `internal/interrupt`: the context a command runs under; it ends on interrupt, SIGTERM or SIGHUP, so a lease is released before the process goes. Also used by `review`.

## Runs on
The caller's machine (Windows, macOS or Linux). The guard and the look run on the pod (Linux with `sh`, `git`, `timeout`, `setpriv`, `getent`, `bash` and an SSH server; `jq` and `cistore` for reports).

## Used by
A session or a daemon that wants a pod for an agent. The pod's session runs `fomo-agents run`.

## Touches
The pool's broker (a lease for one pod), the pod over SSH as root and as the work user, [cistore](cistore.md) (`token` from the driver login at `up`; `report` and `progress` on the pod), [needs-you](needs-you.md), and a small record per pod in the user's config folder (`dev-pod/pods`: address and host key, no secret). `internal/review/scrub` removes secrets from every message ([review](review.md)).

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
* Exit codes: 0 done, 1 `drop` refused, 2 usage, 3 anything else (no pod, a failed stage, no pool answer).

## Avoid
* A secret in the project file: a secret file names the environment variable that holds its text.
* A work user of `root`.

## Removed
None known.

## Quality
* **Invariants:**
  * The guard sends usage only when it is one JSON object of kind `usage` within 8 KB, so it never replaces the pod's last report (FOMO-124).
  * A usage run and send are time-limited, killed with their children, and delay no removal (FOMO-124).
  * `up` never fails because of model-use (FOMO-124).
