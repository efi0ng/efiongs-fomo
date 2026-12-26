---
paths:
  - cmd/cistore
  - cmd/progress
  - internal/boxreading
  - internal/jobtoken
  - internal/progresslog
  - internal/s3
  - internal/sigv4
  - internal/tsauth
  - cistore.toml
  - cistore-read.toml
---
# cistore

## What it is
The one program that talks to a project's CI bucket (any S3-compatible service, path-style) and the job broker in front of it. Generic: the names of the keys that hold the bucket's settings come from the project's config (`--config`, default `tools/cistore.toml`), their values from secrets files read afresh at each use, never from the environment. Commands, config and the broker subjects: `cmd/cistore/README.md`.

* Bucket commands: `put`, `put-dir`, `get`, `list`, `sync`, `presign`, `wait`. `put` sends Content-MD5 and stores the sha256 as object metadata; `get` checks the hash before moving the file into place (`objects.go`), writing the object's exact bytes (CRLF and CR kept) to stdout when OUT is omitted. A failed `sync` says why on stderr and exits 1; what it fetched stays.
* `serve`: the job broker, beside the nats-server `pod-pool broker-config` configures. It is the only holder of the bucket key on that side. It is the broker's auth callout (`callout.go`): a connection with a valid job token becomes a short-lived user, and every static login connects as before. The monitor login may ask only `pods.list` and `cistore.reports`; the driver login (the daemon's and a project's landing tools') may request tokens, ask `cistore.lookup`, subscribe to `cistore.written.>` and send the central Droplet's health reading (a product box's driver login sends its own box's). It issues job tokens, signs one-job upload links, relays written events as `cistore.written.<key>`, keeps each job's last report and last usage message and each box's health readings, stores progress entries, pod records and a job's usage. For a job's own folder it signs get links and lists too.
* Health readings (`reading.go`, `internal/boxreading`): [ci-box](ci-box.md)'s `memory` sends each box's line, and `serve` keeps the last 60 minutes of each box and gives them as `boxes` in the `cistore.reports` answer. The box is the one in the subject, never a field of the message. It reads 10 reading messages a minute of each box, by its own clock; the rest get no reply.
* `token --kind K --job ID --out FILE`: asks `serve` for a token and a one-use Tailscale key with the driver login; the values go only to FILE (mode 0600).
* Client mode (a job's pod, when `CISTORE_JOB_FILE` names a file): `put`, `put-dir`, `report`, `progress`, `needs-you` and `end` go through one session (`session.go`), started hidden in a process group of its own (`detach_*.go`; never `DETACHED_PROCESS`, which would open a window for any program it later starts), that joins the tailnet as an ephemeral node with the job's one-use key and holds the broker connection, so the pod holds no bucket credential. `report` and `progress` also take `--token-file F` (a job file's `token` and `broker`): a direct broker connection with no session or tailnet, for a machine where the session's socket cannot be used (FOMO-97). `get`, `list` and `put-dir` take it too, reaching only that job's folder with no config or bucket key (a [product box](product-box.md)).
* `needs-you [--open-file F] -- COMMAND...`: root only; runs a pod's `needs-you sync --bus-stdio` and forwards its requests through the session ([needs-you](needs-you.md)).
* `progress` (`cmd/progress`, over `internal/progresslog`; its own program, not a cistore command): a plan's progress log. `append --step KEY --role ROLE [--plan SLUG] [--checkout WORKTREE] [--model M] < text` writes one note, `show PLAN [--session ID]` prints the plan's notes in key order and `link PLAN` stores the composed log once as `progress/<slug>/snapshots/<ms>.md` and prints its 24-hour signed link (nothing when there are no notes). The key is `progress/<slug>/entries/<UTC ms>-<step>-<role>-<6 hex>.md` (a taken name is tried again, 3 tries; step and role are at most 32 letters, digits and `-`), the text a two-line header (`## <UTC time> | step <step> | <role>`, `session <id> | harness <h> | model <m> | head <12-char commit>`), a blank line and the note; at most 16 KB with the header. The whole note is scanned with `gitleaks` (run by Go; `--ignore-gitleaks-allow`), each finding becomes `[REDACTED]`, the writer is told the count, and a scan that cannot run, or a finding whose secret is empty or not in the note, refuses the note. Route: the spool file `{"key","text"}` in the dev-pod settings' `[progress] spool` folder where it exists; else, with `FOMO_PROGRESS_TOKEN_FILE`, a spool beside the token sent oldest first through `cistore progress --token-file` (exit 0 deletes the file, 1 keeps it and the newer ones, 3 moves it to `refused/`; exit 1 of `append` when this note was refused); else a put only if absent with the writing key (a HEAD, then a conditional create, `If-None-Match: *`; a bucket that answers 501 or `NotImplemented` to the condition gets the plain put after the HEAD, as before). A bucket error says the operation and the HTTP status only, never the response's text. A spool file is written aside under a name of its own and linked into place, so a name taken is never replaced; a refused file that cannot move to `refused/` stays queued, counted and, when it is the note's own, exit 1. The session is the harness's own variable (`CLAUDE_CODE_SESSION_ID`, `OPENCODE_SESSION_ID`), else `proc-<hash>` of the first ancestor that is no shell, `fomo` or `progress` (`/proc`, `ps`, Toolhelp), else `unknown`. Settings: the `[progress]` table of the project's `factory.toml` (the working folder's, or `--config`; never the `--checkout`'s) (`write`, `read`, `dev_pod`, `folder`, `cistore`); secrets through the Factory's one lookup ([factory folders](factory-folders.md)): the base's secrets files, the working folder's `.env`, `SECRETS_FILES`, the environment; `--secrets-file` replaces only `SECRETS_FILES`. Exit 0 done, 1 refused or not written, 2 a wrong command line or unusable settings. The relay's check of a note (`progresslog.Check`: key pattern, 16 KB text, 32 KB message) is the one both sides use.
* Shared packages: `jobtoken` is the asking side of tokens (also used by `dev-pod up`) and holds `Send`, the direct send with a token file that `report`, `progress` and [model-use](model-use.md)'s `report` share; `s3` and `sigv4` are the few S3 calls and their SigV4 signing; `secretfile` ([factory folders](factory-folders.md)) reads the dotenv-style secrets files; `tsauth` is the Tailscale control API's token and single-use key calls (`serve` makes one for each pod; [ci-box](ci-box.md) makes the box's own).

## Runs on
`serve` on the CI box; the bucket commands on any machine with the secrets files; client mode on a rented pod (the session's caller check is Linux's only).

## Used by
The landing daemon's schedules (`internal/landing/store.go`: `sync --only` fills a records folder, `put --if-absent` claims a day) and project jobs that store and fetch artifacts, whoever holds the driver login (`token`, `wait`), a product box's jobs (`internal/landing/jobstore.go`), and [dev-pod](dev-pod.md) (`up` asks for a pod's token; the guard runs `report`, `progress` and `needs-you` on the pod). The monitor login reads the last reports and the boxes' readings with `cistore.reports`.

## Touches
The bucket (S3 API), the broker ([pod-pool](pod-pool.md) `broker-config` writes `serve`'s login, the driver login and the issuer seed), the Tailscale API (one key per job, for the pod tag only, through `internal/tsauth`), and `POD_POOL_RECORDS` files.

## Gotchas
* The Factory's own progress log settings are the root files `cistore.toml` and `cistore-read.toml` (key names only, no value), named by `factory.toml` `[progress]` with `dev-pod.toml` and `ci-logs`; the write key names must match `dev-pod.toml` `[never_send]`, so a pod never holds the write key. A pod's progress spool is made by the `[account.setup]` linux hook when `FOMO_PLACE=pod`.
* A job token's holder may publish only `cistore.job.<its id>.>`; a `report_kinds` token only `.report` and `.progress`. This rests on the broker's grant, not on `serve`'s list of issued tokens, which a restart empties.
* `serve` keeps its issued ids, written events (for `cistore.lookup`, 12 h at most, a token's longest life), reports and health readings in memory only; a restart loses them. Its token-signing key rests in `token_key_file` (made once, mode 0600, when missing), so tokens survive a restart only when that is set.
* `wait` prints `event SHA` only for an event `serve` relayed for the job's token, and `stored SHA` when the object exists with no event; `stored` is a header anyone holding the bucket key can rewrite, so a caller that needs provenance accepts `event` alone.
* A job's folder is `<folder_prefix>/<kind>/<id>/` at the store's root, whatever a project's log prefix is, so a product box writes only there.
* With no `[keys]` table and a broker in the config, `wait` never looks at the bucket: only a relayed event ends it.
* A subject made from a key replaces `/` with `.` and every other byte outside `A-Za-z0-9_-` with `%XX`, so a name can never add a token or a wildcard.
* The session socket's folder is mode 0700 beside the job file: only the job file's owner reaches the session.
* A central Droplet's broker takes the right to send and hear health readings only at its start; until then the boxes read `can't tell`.
* Turning `progress` on first needs a regenerated broker config that lets `serve` subscribe to `cistore.job.*.progress`.
* A pod record is stored once: a key that already holds an object is not written again. It holds no address, key or lease id. A bucket that is down keeps the file for the next pass; the last pass at SIGTERM takes at most 5 s. A pod the pool lost (`gone`) whose last report says `removing` reads `idle`.
* A report of kind `usage` is held apart from the job's last report, in memory, within the same 8 KB limit, and is never listed by `reports`. A restart loses it.
* A pod's usage goes into its record (`pool.Record.Usage`, beside `report`, written once; its `Why` comes from the report). A job is a pod's when its last non-usage report has kind `dev`, or when its held usage carries the `pod` mark set as that report is dropped first. A pod's usage is never filed under `usage/`; one that goes stale before its record is dropped.
* Any other job's last usage is stored once, with a write-once put, at `<records parent>/usage/<yyyy-mm>/<job>.json` (job from the subject, month from `serve`'s UTC clock). That happens when any report of the job carries top-level `"final":true` (the report envelope's optional `final`) or when its reports are dropped. A failed put is retried on the next pass. With no records folder nothing is stored and it is logged once.
* The sender contract: an account session sends its usage, then a report with `"final":true`, and never uses kind `dev`.
* `progress` entries are never replaced: the relay and the tool both put only if the key is absent, and a key matches `progresslog.KeyPattern` (`progress/<slug>/entries/<name>.md`) or the relay refuses it for good.
* Exit codes: 0 done (including `exists`), 1 the operation failed, 2 usage, config or a missing key; `progress` and `report` exit 3 for a refusal that will not change (a file that is not an entry or a report, or `serve` said no).

## Avoid
* A caller polling the bucket itself: wait for an object with `cistore wait`.
* Reading the pod records folder from anything but `cistore serve` (proposed).
* A bucket key, token, link or response body in output, logs or errors: errors name the operation and the status only.
* Committing the built `cmd/cistore/cistore` binary: it is ignored.
* A bucket credential on a job's pod: client mode reads no config or secrets file.

## Removed
None known.

## Quality
* **What matters most:** safety (no secret reaches the bucket), then portability across Windows, Linux and Mac, then simplicity (for `progress`).
* **Invariants:**
  * A job leaves at most one usage object: the write-once put under `usage/<yyyy-mm>/<job>.json`, with the job from the subject (FOMO-124).
* **Evidence a change needs:** for a change to the broker or token path, a trial on a throwaway box shows that `serve` runs as the daemon user, a pod's job file is in a root-only folder the work user cannot read, the pod reaches the broker port and not ssh, an expired token and a reused tailnet key are refused, and no token or key is in the journal, pod output, `/tmp` or `/var/log`.
