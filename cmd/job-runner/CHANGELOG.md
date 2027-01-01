# job-runner changelog

## 0.6.0

- Every broker sign-in is with a key. A credentials file that holds only a password is refused, saying to run `ci-box computer set-up` on a computer.

## 0.5.0

- A broker credentials file may hold a key in place of a password.

## 0.4.6

- Built with the module's new requirements (age and terminal input, for `ci-box computer`); nothing in what it does changes.

## 0.4.5

- Signs in to the broker with a key where one lies beside the login file.

## 0.4.4

Built with the pool's new `registry_id` of a repository's `image`. Nothing changes in what this tool does.

## 0.4.3

* Built with the pool's new per-repository CPU pod size; nothing it does changes.

## 0.4.2

* Reads a box file or pool file that has repository tables (`[[pods.repository]]`, `[[repository]]`). An older release refuses such a file.

## 0.4.1

Rebuilt with the shared broker-config code; no change in behaviour.

## 0.4.0

The job file may set `box = "<name>"`: the service and its callers then use the subjects `jobs.<name>.start`, `get`, `list` and `stop` and the bucket `jobs-<name>`, so job services on one broker do not answer each other. Without the key nothing changes.

## 0.3.2

No change in what it does: it imports packages that gained the Factory host file's place and reader (`machinedir.HostFiles`, `agentconf.ReadHost`).

## 0.3.1

No change in what it does: it imports packages whose names and settings moved with the rename of map-audit to map-caretaker.

## 0.3.0

The default folders are the Factory's own, under one machine folder (`efiongs-fomo` in the local app data folder on Windows, in the user config folder elsewhere); an older folder is used while it exists and the new one does not. Downloaded programs start afresh in the Factory's cache folder. `AFT_CACHE` and every path setting still win.

## 0.2.2

Its children never open a console window, and their process-group, breakaway and job-object flags are added to the starter's.

## 0.2.1

The suite's shared dependency list changed (the Monitor's window libraries were added), which gives every tool a new version number. What this tool does has not changed.

## 0.2.0

A kind in the job file may list `args_match`: regular expressions, each matched against a whole argument of a start. An argument that matches only in part is refused, and a pattern that does not compile is refused when the file loads. `args` still lists exact arguments.

## 0.1.21

The pool's lease record can carry a list of issues a run met and a flag that its model spend was not known in full (both optional); nothing in this tool changes in what it does.

## 0.1.20

* A leased pod refused as busy is reported with its whole reading: host CPUs, load, free CPUs, workers and slowdown.

## 0.1.19

* A leased pod dropped at its ready limit is named with the last read that failed on its own, not with the read the limit cut off (`i/o timeout`).

## 0.1.18

Built with the SSH test server as extended for the landing tool's tests (a test helper); nothing changes in this tool.

## 0.1.17

Built with the pod pool's package as changed for landing leases (the request's optional landing fields, the grant's `card` and `running_since`); nothing changes in this tool.

## 0.1.16

Rebuilt with the shared pod `Record` that gained an optional `usage` field; no change in behaviour.

## 0.1.15

Rebuilt with the shared broker package, whose generated config now also carries the `models.login` service (the Monitor serves it to agents). No change in what this tool does.

## 0.1.14

The shared broker configuration package gained the subject cistore.job.*.progress for cistore serve; nothing changes here.

## 0.1.13

The Go module path is now github.com/efi0ng/efiongs-fomo and --version reports the suite as (efiongs-fomo <suite>), after the repository rename.

## 0.1.12

Rebuilt: it shares the pool protocol package, which gained optional `origin` and `ran` fields. No change in behaviour.

## 0.1.11

No change in what it does: it is rebuilt because the needs-you service package it includes changed (a dismissal of a question whose source is out of reach clears it at once).

## 0.1.10

No change in what it does: it is rebuilt because the needs-you service package it includes changed (a question line carries an `asked` field).

## 0.1.9

No change in what it does: it is rebuilt because the needs-you service package it includes changed (a question is named by a key, not its title; protocol version 2).

## 0.1.8

No change in what it does: it is rebuilt because the needs-you service package it includes changed (an answer whose question went is kept and shown as not delivered).

## 0.1.7

Nothing changes for this tool: it shares the broker config package, which now also makes the needs-you service's login and the owner's computers' login.

## 0.1.6

No change of behaviour: rebuilt with the broker config of `internal/brokerconf`, which now also lets the monitor login call `cistore.reports`.

## 0.1.5

Nothing changes for this tool: it shares the pool client package, which gained a `List` call.

## 0.1.4

No change in behaviour: the pool package it shares with `pod-pool` gained dev pods and CPU pods.

## 0.1.3

Nothing changes for this tool: it shares the pod pool package, which changed for pod-pool.

## 0.1.2

A job still running after a restart of the service is now stopped like any other: `stop ID` and `stop` with no id interrupt its whole process group, kill it after `grace_seconds`, and its record ends `stopped` (before, `stop ID` was refused as started by an earlier run and `stop` with no id skipped it). A record whose process id now belongs to a process that does not lead its own process group (the id was reused) is closed as `unknown` at the start and never signalled. On Windows a job cannot outlive the service, so a process under a recorded id there is always closed as `unknown`. A job adopted this way has no time limit applied and no exit code; if it ends by itself it is `unknown`. `stop` with no id replies with the jobs still running after the interrupt; one that ends at once is not in the reply.

## 0.1.1

No behaviour change of its own: it imports the pool protocol, whose reply gained the optional `full` field (set when `refuse_if_full` refuses at once because the pool is full).

## 0.1.0

New tool `job-runner`: the job service. `job-runner serve --config F` runs a project's long jobs as child processes, from a fixed list of kinds in the config (command, working folder, time limit in seconds, and the only arguments a start may add), and keeps each job's state (`running`, `ended` with its exit code, `killed` at its time limit, `stopped`, `unknown`) in the JetStream bucket `jobs` of the pod pool's broker. It answers `jobs.start`, `jobs.get`, `jobs.list` and `jobs.stop`; `start ID KIND [ARG...]`, `get ID`, `list` and `stop [ID]` call them (`--json` prints the reply as received, `--timeout S` is 1 to 30 seconds; exit 3 means the service has no record of the id, exit 1 a refusal or no answer). A start of a known id starts nothing. `stop` and the time limit interrupt a job (SIGINT to its process group; on Windows Ctrl-Break, which only reaches a job sharing the service's console), wait `grace_seconds`, then kill it and everything it started (a process group on Linux and macOS, a job object on Windows). A record left running whose process is gone when the service starts is closed as `unknown`. Needs the logins `pod-pool broker-config` now writes: `jobs.json` for `serve`, `jobcaller.json` for the callers.
