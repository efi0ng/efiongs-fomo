# dev-pod changelog

## 1.1.0

`[report]` gains an optional `usage` command, run beside `status`: the guard runs it as the work user, under the same time limit, at the first step, then at most every 10 minutes, and sends its first line through `cistore report` as a message of kind `usage` (one JSON object within 8 KB, only when it changed), and once more when it starts removing the pod. A run that fails or hangs sends nothing and delays no removal. `up` now also downloads `model-use` on every pod from the suite release it was built from, checks its sha256 against the manifest and places it at `/usr/local/bin/model-use`; a local build or a failed check places nothing and `up` warns. Also rebuilt with the shared pod `Record` that gained an optional `usage` field. A project with no `usage` line behaves as before. Needs a suite release that carries `model-use`.

## 1.0.1

Rebuilt with the shared broker package, whose generated config now also carries the `models.login` service (the Monitor serves it to agents). No change in what this tool does.

## 1.0.0

`dev-pod up` no longer passes `--user-settings` to `fomo-agents install`, which has no such flag any more (it comes with this suite's `fomo-agents` 1.0.0, the one `up` downloads): a pod no longer gets the orchestrator model `[agents.<harness>] model` in the work user's own settings, and the warning about two repositories naming different models is gone. Changes to know: a pod session loads `.fomo/` and gets that model only through `fomo-agents run <harness>`; started plainly, a harness uses its default model, and `claude` needs `--plugin-dir .fomo` to load `.fomo/`.

## 0.9.0

`dev-pod up` reads the `factory.toml` of every repository in `repos` (it read the first only). Each one with an `[agents]` table gets `fomo-agents install --project` run as the work user in its clone, and no home-folder install; the other repositories are untouched. It writes no environment variable (Claude Code's first start needs the project's tracked `.claude/settings.json` to carry `env.CLAUDE_CODE_SYNC_PLUGIN_INSTALL` = `"1"`; `fomo-agents check --project` warns without it) and passes `--user-settings`, so the orchestrator model `[agents.<harness>] model` is written into the work user's settings and pod sessions start with it. A project-mode exit 3 fails `up` at the set-up stage; a `warning:` line of an exit 0 reaches the output. Needs a suite release whose `fomo-agents` has `--project`. The new `windows` CI job is a separate change.
Changes to know: on a pod, a repository with `[agents]` but without the tracked pointer settings gets no workflow (the home-folder install no longer runs for it; `fomo-agents check --project` names the missing pointers). `up --json` `package` can be a comma-separated list of tags, one per repository. When two repositories name different models for the harness, the later overwrites the earlier and `up` warns.

## 0.8.0

The guard sends progress entries: with `[progress] spool` in the project file (and `[report]`) it scans each spooled file with gitleaks, replaces every secret found with [REDACTED] and sends the entry through `cistore progress`, oldest first; a send that cannot be made keeps the file and holds the lease marker for at most 30 minutes past idle. A scan that cannot run keeps the file unsent. A file over 32 KB (or whose text is over 16 KB), that is no entry or that the relay refuses moves to `refused/`. The report gains `progress_unsent`, `progress_refused` and `progress_redacted` (a count, never what was redacted). The pod needs `gitleaks` and `jq`.

## 0.7.0

`up` places the Factory workflow package when the project's `factory.toml` (at the root of the first of `repos`) has an `[agents]` table: after the set-up and the `--latest` update it downloads `fomo-agents` from its own suite's release (checked against the release manifest; a local build or a suite without the tool is refused with a warning and `up` goes on) and runs `fomo-agents install` as the work user. The tag and the tool's warnings are printed (`--json`: `package`, `warnings`); a failing install fails `up` at the set-up stage. A harness that `agents.harnesses` does not list gets a warning and the package defaults. Projects without `[agents]` are unchanged.

## 0.6.3

No change to the installed guard: its test no longer races the report and sync it starts in the background, which failed `go test` now and then on a busy machine. Nothing to reinstall.

## 0.6.2

The dev pod idle guard no longer counts a program that is blocked with no CPU use (such as a background command left behind by a finished session) as work: it counts a program only when it is new, unreadable or its CPU time rose since the previous check. The guard also writes its state each check, which `dev_pod list` now shows. Reinstall the guard on running pods to get both; an older guard keeps the old rule and `list` falls back to its one-shot check.

## 0.6.1

The Go module path is now github.com/efi0ng/efiongs-fomo and --version reports the suite as (efiongs-fomo <suite>), after the repository rename.

## 0.6.0

`dev-pod up` takes `--asked-by` (`session`, `daemon` or `schedule`) and `--asked-for` (an issue or pull request), and sends them with the machine's host name as the pod request's `origin`, for the pod's record.

## 0.5.4

No change in what it does: it is rebuilt because the needs-you service package it includes changed (a dismissal of a question whose source is out of reach clears it at once).

## 0.5.3

No change in what it does: it is rebuilt because the needs-you service package it includes changed (a question line carries an `asked` field).

## 0.5.2

No change in what it does: it is rebuilt because the needs-you service package it includes changed (a question is named by a key, not its title; protocol version 2).

## 0.5.1

No change in what it does: it is rebuilt because the needs-you service package it includes changed (an answer whose question went is kept and shown as not delivered).

## 0.5.0

New optional `[needs_you]` table (it needs `[report]`): the idle guard runs the pod's `needs-you sync` every `every_seconds`, with its broker calls going through cistore's session (root's), never the work user's. A pod with an unanswered question is kept past `idle_minutes`, up to `keep_hours` (the pool's own limit still applies); once the question is answered the idle clock starts again. A `sync` that fails or hangs (stopped after `timeout_seconds`, at least 90, with everything it started) keeps no pod and holds up no report, idle clock or removal. The guard adds the `needs-you` program to `idle_ignore` and `idle_ignore_children` itself. Absent, nothing runs; a pod needs `needs-you` and `cistore` on it, and a needs-you file with `source = "pod.<id>"` and a `state_dir` the work user can write (no `[broker]` is read). Pods already running keep the guard they were started with.

## 0.4.0

A worktree's uncommitted files are summed up in one line, `<folder>: N uncommitted files, +A -D` (tracked changes against `HEAD` and untracked files git does not ignore), in place of one line per file. This is the text of the guard's `unpushed_detail` and of `drop` when it refuses. What counts as unpushed work, and when a pod is kept or removed, are unchanged. When git cannot count (a branch with no commit yet), the line says so and the work still counts as unpushed.

## 0.3.0

A dev pod reports its state. With `[report]` in the project file (`broker`, `driver_credentials_file`, `kind`; optional `cistore`, `status`), `up` asks the broker for a job token named for the pod and puts it in a root-only folder on the pod; the idle guard then reports every 60 s through `cistore report` (state, idle time, unpushed work, when the pod goes, the status command's JSON line) and keeps reporting after it clears the lease marker. Without a token `up` goes on and says the pod will not report. The pod needs `jq` and `cistore`. The guard looks for unpushed work every minute while idle and every 5 minutes while working; its own look and status command never count as work. `list` and `drop` are unchanged. Add `[report]` to the project file to use it; a file without it works as before.

## 0.2.1

No change of behaviour: rebuilt with the broker config of `internal/brokerconf`, which now also lets the monitor login call `cistore.reports`.

## 0.2.0

An idle dev pod shown in Herdr is removed again: Herdr's core runs `git` every minute, and the guard read that as work, so the pod stayed until its age limit. New optional key `idle_ignore_children` in the project file: those of `idle_ignore` whose own finished commands are no work either (for Herdr: `["herdr-core", "hc"]`). Without it nothing changes.

## 0.1.1

A dev pod idle with everything pushed is no longer kept by being looked at: the look at unpushed work that `dev-pod list` and `drop` run on it does not restart its idle clock. The session's own `git` still does. A pod already up keeps the guard it was given.

## 0.1.0

A dev pod idle for the project file's `idle_minutes` (for example 30) with everything pushed is removed; idle with unpushed work, it is kept; the pool's age limit (for example 12 hours) is the hard limit and removes it whatever it holds. The pool alone does not remove an idle dev pod: the guard this tool starts on the pod does.
New tool: `dev-pod up`, `drop` and `list` bring up, remove and list the pod pool's dev pods (see its README for the project file, the results and the exit codes). `up` asks for a CPU dev pod (`--gpu` for one with a graphics card), logs in as root with the pool's key, puts the caller's own SSH key on root and on the work user, uploads the project's secret files (mode 600, owned by the work user, never on a command line), then runs the project's set-up (and with `--latest` the harness's update) as the work user, so the set-up can use them, starts the idle guard, and last confirms the lease with the one renew a dev lease needs (the whole set-up must fit in the pool's `lease_minutes`; a killed `up` leaves no pod); a failure at any stage, Ctrl-C included, removes the pod and names the stage. `drop` refuses (exit 1) on unpushed work (in the listed repositories and any other under the work user's home), a look that failed or a pod that does not answer, unless `--force`; with the pool silent it clears the pod's lease marker by SSH. Needs the pool from the `pod-pool` release with dev pods, the agents' and the monitor's broker logins, and `sh`, `git`, `timeout`, `setpriv` and `getent` on the pod.
