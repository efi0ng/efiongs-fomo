# cistore changelog

## 0.14.1

`get` with the bucket key says `not found` for an object that is not there, as it does with a token file. The landing daemon reads those words as "no such object", so a requested full run now starts for a commit with no pass on record, and a release that needs a full pass says that none is on record. A missing bucket, a refused read and a store that does not answer are still failures.

## 0.14.0

- Every broker sign-in is with a key. A credentials file that holds only a password is refused, saying to run `ci-box computer set-up` on a computer.

## 0.13.0

- `serve` keeps dialling after the broker refused its key twice.
- A job finds the broker by its tailnet name.

## 0.12.1

- Built with the module's new requirements (age and terminal input, for `ci-box computer`); nothing in what it does changes.

## 0.12.0

- `serve`, `wait` and `token` sign in to the broker with a key where one lies beside the login file, else with the password.

## 0.11.2

Built with the pool's new `registry_id` of a repository's `image`. Nothing changes in what this tool does.

## 0.11.1

* Built with the pool's new per-repository CPU pod size; nothing it does changes.

## 0.11.0

Also reads `settings.<identity>.env` from the Factory's secrets folder, after `secrets.<identity>.env` and winning over it; nothing needs to move; on Windows, a name in the checkout's `.env` and two spellings of a name in one file now match in any case.

## 0.10.2

A relative `SETTINGS_FILE` or `SECRETS_FILES` path written in a checkout's `.env` is now read from that checkout's folder, not from the folder the command runs in. Absolute paths and paths set in the environment are as before.

## 0.10.1

* Reads a box file or pool file that has repository tables (`[[pods.repository]]`, `[[repository]]`). An older release refuses such a file.

## 0.10.0

`serve` takes each box's health reading, keeps the last 60 minutes of each and gives them in the `cistore.reports` answer, in the new field `boxes`. It reads at most 10 such messages a minute from each box.

## 0.9.0

A host that holds a job's token and no bucket key can now read and list that job's own folder, as well as write to it: `get`, `list` and `put-dir` take `--token-file F` (the file `cistore token` wrote) and reach only that folder, through links `cistore serve` signs for one object at a time. `wait` with a config that has a broker and no `[keys]` table waits for the written event alone. `serve` answers these on the job's link subject, so the broker's config does not change; the central Droplet's `serve` must be of this release before a product box asks it.

## 0.8.3

No change in what it does: it imports packages that gained the Factory host file's place and reader (`machinedir.HostFiles`, `agentconf.ReadHost`).

## 0.8.2

The shared identity check moved into the secrets package; no change in behaviour.

## 0.8.1

No change in what it does. It is built with the review packages, which no longer know PI (a review file needs `harness = "opencode"`).

## 0.8.0

Settings and secrets are read from the Factory's own folder first: the base's `secrets` folder holds `settings.env`, `secrets.env` and `secrets.<FOMO_IDENTITY>.env` (the identity is a name, never a path; `plan new` copies it into a worktree's `.env`). The checkout's `.env`, the files `SETTINGS_FILE` and `SECRETS_FILES` name, and the environment follow, each beating the one before; an empty value is unset and replaces nothing. A set `SETTINGS_FILE` no longer replaces the Factory's file, and `--secrets-file` replaces only the project's `SECRETS_FILES`.

On Windows names match in any case (the environment, `LOCALAPPDATA`); a relative `XDG_CONFIG_HOME` or `XDG_CACHE_HOME` is ignored; a later empty assignment in the same file does not erase an earlier value. The help and README describe this lookup.

## 0.7.7

The relay's check of a progress entry (the key pattern, the 16 KB text and 32 KB message limits) moved to a package the `progress` tool shares, so a note the tool writes passes the relay's check by construction. The relay and `cistore progress` behave as before.

## 0.7.6

Starts its programs through the Factory's command starter, so a program started by one with no console window opens none. The session `cistore` starts in client mode is hidden in a process group of its own, no longer DETACHED_PROCESS.

## 0.7.5

The suite's shared dependency list changed (the Monitor's window libraries were added), which gives every tool a new version number. What this tool does has not changed.

## 0.7.4

The pool's lease record can carry a list of issues a run met and a flag that its model spend was not known in full (both optional); nothing in this tool changes in what it does.

## 0.7.3

`cistore report --token-file` and `cistore progress --token-file` send through `internal/jobtoken` now, which `model-use report` shares. The wait for the broker's reply is still 120 seconds after the connection; what differs is that the message's bytes go as they are in the file, not re-encoded (a message with extra spaces or another key order reaches the broker as written).

## 0.7.2

No change in what it does: it is rebuilt because the Tailscale key call it made for each pod moved to a package the CI box program shares (`internal/tsauth`).

## 0.7.1

Built with the pod pool's package as changed for landing leases (the request's optional landing fields, the grant's `card` and `running_since`); nothing changes in this tool.

## 0.7.0

A report of kind `usage` (sent with `cistore report`, the same subject and token) is kept by `serve` in a slot of its own per job: it never replaces the job's last report and `reports` does not list it. A pod's record gains the field `usage` beside `report`. A job with no pod record has its last usage stored once when it ends (a report with `"final":true`, or its reports dropped for silence), under `<parent of the records folder>/usage/<yyyy-mm>/<job>.json` (write-once put; a pod's job is told by the `dev` kind of its last report); with no records folder set, nothing is stored and `serve` logs that once.

## 0.6.1

No change in what it does: it is rebuilt because the shared secrets-file package gained a lookup used by `review`.

## 0.6.0

`cistore report FILE --token-file F` sends the report straight to the broker named in F with that token (a report-only `report_kinds` token will do), as `progress --token-file` does: no session and no tailnet join, for a machine where the session's socket cannot be used. The file is checked before any connection (one JSON object, `"v":1`, a `kind`, at most 8 KB). `report` now exits as `progress` does: 0 sent, 1 not delivered (try again), 3 refused for good; a file that is not a report was exit 1 and is now exit 3, through the session too. The token is never printed.

## 0.5.0

serve relays progress entries: a new subject, cistore.job.<id>.progress ({"key","text"}), open to every job token, a report-only one included. With `[serve] progress = true` it stores the text at <folder_prefix>/progress/<slug>/entries/<name>.md (16 KB, never overwriting) and answers ok only after the put. New command: `cistore progress FILE [--token-file F]` sends one entry through the session or, with a token file, straight to the broker (exit 3: refused for good). Regenerate the broker configuration (`pod-pool broker-config`) so serve may subscribe to the new subject.

## 0.4.1

The Go module path is now github.com/efi0ng/efiongs-fomo and --version reports the suite as (efiongs-fomo <suite>), after the repository rename.

## 0.4.0

With `CISTORE_POD_RECORDS` (the folder `pod-pool serve` writes records to) and `CISTORE_POD_RECORDS_FOLDER` (a bucket folder), `cistore serve` stores each pod record every 10 seconds at `FOLDER/<YYYY-MM>/<file name>`, with the last report it holds for the pod, once (an existing key is not overwritten), and deletes the file; a bucket that is down keeps the files and they are tried again, and a last pass runs at SIGTERM. A record of a pod whose pool reason is "gone" but whose report says it was removing itself reads "idle". Set both or neither.

## 0.3.4

No change in what it does: it is rebuilt because the needs-you service package it includes changed (a dismissal of a question whose source is out of reach clears it at once).

## 0.3.3

No change in what it does: it is rebuilt because the needs-you service package it includes changed (a question line carries an `asked` field).

## 0.3.2

No change in what it does: it is rebuilt because the needs-you service package it includes changed (a question is named by a key, not its title; protocol version 2).

## 0.3.1

No change in what it does: it is rebuilt because the needs-you service package it includes changed (an answer whose question went is kept and shown as not delivered).

## 0.3.0

`serve`'s auth callout gives every job token the right to publish `needsyou.pod.<its id>.*` as well: its own list of what waits on the owner, and its own answers, through the CI account's needs-you service. A token can never send an answer, read the merged list or speak for another pod or a computer. Needs the broker config `pod-pool broker-config` now writes; the rest of what a token may do is unchanged.

New `cistore needs-you [--open-file F] -- COMMAND...`, for a dev pod's guard, run as root: it starts COMMAND (the work user's `needs-you sync --bus-stdio`) and answers the requests the command writes through the job's session, which holds the token, so the work user never has it. The session's local socket gains a `needsyou` request, taken only from a caller the kernel says is root (Linux; refused elsewhere) and only for put, collect and confirm, sent under the session's own job whatever the command names. With `--open-file` it keeps the number of questions in the last list the service took. It exits 1 when the service answered none of the command's requests. Needs the broker config `pod-pool broker-config` now writes.

## 0.2.1

No change of behaviour: the token request moved to `internal/jobtoken`, which `dev-pod up` also uses.
`serve` sets its clock before it answers anything, so its tests no longer race.

## 0.2.0

`cistore report FILE` sends a job's report (one JSON object of at most 8 KB: `{"v":1,"kind":...,"every_s":...,"body":...}`) through its session; `serve` keeps the last one of each job for 12 hours and answers `cistore.reports` (the monitor login) with them. New optional `[serve]` keys: `token_key_file` (the token-signing key rests there, mode 0600, made when missing, so a restart keeps live tokens good) and `report_kinds` (kinds whose tokens hold no folder and get no upload link). A job's session keeps reconnecting after a refused login, and a report-only job's session also after a failed first connection. Re-run `pod-pool broker-config` to give the broker the new subjects; a config without the new keys works as before.

## 0.1.0

First release: `cistore`, the one program that talks to a project's S3-compatible CI/CD bucket. `put KEY FILE [--if-absent]`, `put-dir PREFIX FOLDER [--no-overwrite]` (regular files only, never following a link; each object stores its sha256 as `x-amz-meta-sha256` and an unchanged one is skipped), `get KEY [OUT] [--sha256 HEX]` (refuses other content), `list PREFIX`, `sync PREFIX FOLDER [--only GLOBS]`, `presign put|get KEY --ttl D` and `wait KEY --timeout S` (polls at most once every 10 s). Generic: the names of the four keys (endpoint, bucket, key id, secret) come from a config file (`--config`, else `tools/cistore.toml`), the values from the secrets files (`--secrets-file`, repeatable, else `SECRETS_FILES`), read at each use. Exit 0 done, 1 failed, 2 usage or config. See `cmd/cistore/README.md`.
It also has `serve` (the job broker: job tokens, an auth callout, signed put links, the relay of `written` events, single-use Tailscale keys for the pod tag) and `token --kind K --job ID --out FILE` (a driver asks `serve`; the token and the Tailscale key go to a 0600 file only); config tables `[broker]` and `[serve]`, and the broker side comes from `pod-pool broker-config` of the same suite release.
It also has client mode: with `CISTORE_JOB_FILE` naming a job file, `put` and `put-dir` use one session per job (Go tsnet, the token, signed links, a `written` event after each upload; no bucket credential is read), and `cistore end` ends it. `wait KEY` now listens for the `written` event (then checks the bucket, and again after a reconnect) and prints `event SHA256` or `stored SHA256`; it polls only when the broker is unreachable. The job file written by `token` also holds `broker`. `list` and `sync` now send the prefix in the query only (a prefix in the path failed on the real bucket).
`wait` prints `event SHA256` for any hash from an event `serve` relayed (live, or from `serve`'s in-memory record of the key, asked on subscribing and after each reconnect; `cistore.lookup`, a new driver right in `broker-config`) and `stored SHA256` only when no event exists. The put link a job asks for carries the file's sha256 and is signed with `x-amz-meta-sha256`.
Every upload sends `Content-MD5` (a bucket with Object Lock answers 400 without it): `put` and `put-dir` sign it, and the job's link request carries the file's md5 so `serve` signs `content-md5` and `x-amz-meta-sha256` into the link. `presign` takes `--sha256` and `--md5` to sign them.
