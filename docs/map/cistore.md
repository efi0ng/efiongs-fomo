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
The one program that talks to a project's CI bucket (any S3-compatible service, path-style) and the job broker in front of it. Generic: the names of the keys that hold the bucket's settings come from the project's config (`--config`, default `tools/cistore.toml`); their values come from the [shared secrets lookup](factory-folders.md), read afresh at each use, with the process environment taking precedence. Commands, config and the broker subjects: `cmd/cistore/README.md`.

* Bucket commands: `put`, `put-dir`, `get`, `list`, `sync`, `presign`, `wait`. `put` sends Content-MD5 and stores the sha256 as object metadata; `get` checks the hash before moving the file into place (`objects.go`), writing the object's exact bytes (CRLF and CR kept) to stdout when OUT is omitted. A `sync` operation that fails says why on stderr and exits 1; what it fetched stays.
* `serve`: the job broker, beside the nats-server `pod-pool broker-config` configures. It holds the bucket key for brokered jobs. It is the broker's auth callout (`callout.go`): a connection with a valid job token becomes a short-lived user, and static logins and each listed computer's keys bypass the callout. `serve` keeps dialling a broker that refused its login, never giving up after two refusals. The monitor login may ask only `pods.list` and `cistore.reports`; the driver login (the daemon's and a project's landing tools') may request tokens, ask `cistore.lookup`, subscribe to `cistore.written.>` and send the central Droplet's health reading (a product box's driver login sends its own box's). It issues job tokens, signs one-job upload links, relays written events as `cistore.written.<key>`, keeps each job's last report and last usage message and each box's health readings, stores progress entries, pod records and a job's usage. For a job's own folder it signs get links and lists too.
* Health readings (`reading.go`, `internal/boxreading`): [ci-box](ci-box.md)'s `memory` sends each box's line, and `serve` keeps the last 60 minutes of each box and gives them as `boxes` in the `cistore.reports` answer. The box is the one in the subject, never a field of the message. It reads 10 reading messages a minute of each box, by its own clock; the rest get no reply.
* `token --kind K --job ID --out FILE`: asks `serve` for a token and a one-use Tailscale key with the driver login; the values go only to FILE (mode 0600).
* Client mode (a job's pod, when `CISTORE_JOB_FILE` names a regular file): `put`, `put-dir`, `report`, `progress` and `needs-you` go through one session (`session.go`). `end` stops that session or cleans up its files if it is already gone. On Windows the session starts hidden in a process group of its own (`detach_*.go`; never `DETACHED_PROCESS`, which would open a window for the first program it later starts). It joins the tailnet as an ephemeral node with the job's one-use key and holds the broker connection, so the pod needs no bucket credential for client mode. The broker's address is a tailnet name: the session hands it to the tailnet's own dialer unresolved (`nats.SkipHostLookup`), since a userspace pod's system resolver may not know it. `report` and `progress` also take `--token-file F` (a job file's `token` and `broker`): a direct broker connection with no session or tailnet join, for a machine where the session's socket cannot be used (FOMO-97). `get`, `list` and `put-dir` take it too, reaching only that job's folder with no config or bucket key (a [product box](product-box.md)).
* `needs-you [--open-file F] -- COMMAND...`: root only; runs a pod's `needs-you sync --bus-stdio` and forwards its requests through the session ([needs-you](needs-you.md)).
* `progress` (`cmd/progress`, over `internal/progresslog`; its own program, not a cistore command): a plan's progress log. `append --step KEY --role ROLE [--plan SLUG] [--checkout WORKTREE] [--model M] < text` writes one note, `show PLAN [--session ID]` prints the plan's notes in key order and `link PLAN` stores the composed log once as `progress/<slug>/snapshots/<ms>.md` and prints its 24-hour signed link (nothing when there are no notes). The key is `progress/<slug>/entries/<UTC ms>-<step>-<role>-<6 hex>.md` (a taken name is tried again, 3 tries; step and role are at most 32 letters, digits and `-`), the text a two-line header (`## <UTC time> | step <step> | <role>`, `session <id> | harness <h> | model <m> | head <12-char commit>`), a blank line and the note; at most 16 KB with the header. The whole note is scanned with `gitleaks` (run by Go; `--ignore-gitleaks-allow`), each finding becomes `[REDACTED]`, the writer is told the count, and a scan that cannot run, or a finding whose secret is empty or not in the note, refuses the note. Route: the spool file `{"key","text"}` in the dev-pod settings' `[progress] spool` folder where it exists; else, with `FOMO_PROGRESS_TOKEN_FILE`, a spool beside the token sent oldest first through `cistore progress --token-file` (exit 0 deletes the file, 1 keeps it and the newer ones, 3 moves it to `refused/`; exit 1 of `append` when this note was refused); else a put only if absent with the writing key (a HEAD, then a conditional create, `If-None-Match: *`; a bucket that answers 501 or `NotImplemented` to the condition gets the plain put after the HEAD). A refused file that cannot move to `refused/` stays queued, counted and, when it is the note's own, exit 1. The session is the harness's own variable (`CLAUDE_CODE_SESSION_ID`, `OPENCODE_SESSION_ID`), else `proc-<hash>` of the first ancestor that is no shell, `fomo` or `progress` (`/proc`, `ps`, Toolhelp), else `unknown`. Settings: the `[progress]` table of the project's `factory.toml` (from the working folder up, or `--config`; never the `--checkout`'s) (`write`, `read`, `dev_pod`, `folder`, `cistore`); secrets through the Factory's one lookup ([factory folders](factory-folders.md)). The relay's check of a note (`progresslog.Check`: key pattern, 16 KB text, 32 KB message) is the one both sides use.
* Shared packages: `jobtoken` is the asking side of tokens (also used by `dev-pod up`) and holds `Send`, the direct send with a token file that `report`, `progress` and [model-use](model-use.md)'s `report` share; `s3` and `sigv4` are the few S3 calls and their SigV4 signing; `secretfile` ([factory folders](factory-folders.md)) reads the dotenv-style secrets files; `tsauth` is the Tailscale control API's token and single-use key calls (`serve` makes one for each pod; [ci-box](ci-box.md) makes the box's own).

## Runs on
`serve` on the CI box; the bucket commands on any machine with the bucket settings and keys; client mode on a rented pod (the session checks the caller's user for `needs-you`, on Linux only).

## Used by
The landing daemon's schedules (`internal/landing/store.go`: `sync --only` fills a records folder, `put --if-absent` claims a day) and project jobs that store and fetch artifacts, whoever holds the driver login (`token`, `wait`), a product box's jobs (`internal/landing/jobstore.go`), and [dev-pod](dev-pod.md) (`up` asks for a pod's token; the guard runs `report`, `progress` and `needs-you` on the pod). The [Monitor](monitor.md) reads `cistore.reports`.

## Touches
The bucket (S3 API), the broker ([pod-pool](pod-pool.md) `broker-config` writes `serve`'s login, the driver login and the issuer seed), the Tailscale API (one key per job, for the pod tag only, through `internal/tsauth`), and `POD_POOL_RECORDS` files.

## Gotchas
* The Factory's write key names in `cistore.toml` must match `dev-pod.toml` `[never_send]`, so a pod never holds the write key.
* On `cistore` subjects, a job token's holder may publish only `cistore.job.<its id>.>`; a `report_kinds` token only `.report` and `.progress`. Both can also publish needs-you requests for their own pod id. These permissions come from the broker's grant, not from `serve`'s list of issued tokens, which a restart empties.
* `serve` keeps its issued ids, written events (for `cistore.lookup`, 12 h at most, a token's longest life), reports and health readings in memory only; a restart loses them. Its token-signing key rests in `token_key_file` (made once, mode 0600, when missing), so tokens survive a restart only when that is set.
* `wait` prints `event SHA` only for an event `serve` relayed for the job's token, and `stored SHA` when the object exists with no event; `stored` is a header anyone holding the bucket key can rewrite, so a caller that needs provenance accepts `event` alone.
* A job's folder is `<folder_prefix>/<kind>/<id>/` at the store's root, whatever a project's log prefix is, so a product box writes only there.
* If the broker config does not yet let `serve` subscribe to `cistore.job.*.progress`, regenerate it before turning `progress` on.
* A report of kind `usage` is held apart from the job's last report, in memory, within the same 8 KB limit, and is never listed by `reports`. A restart loses it.
* A pod's usage goes into its record (`pool.Record.Usage`, beside `report`, written once; `Why` changes from `gone` to `idle` if the last report says `removing`). A job is a pod's when its last non-usage report has kind `dev`, or when its held usage carries the `pod` mark set as that report is dropped first. A pod's usage is never filed under `usage/`; stale usage is dropped if its record has not been stored yet.
* Any other job's last usage is stored once, with a write-once put, at `<records parent>/usage/<yyyy-mm>/<job>.json` (job from the subject, month from `serve`'s UTC clock). That happens when any report of the job carries top-level `"final":true` (the report envelope's optional `final`) or when its reports are dropped. A failed put is retried on the next pass. With no records folder nothing is stored and it is logged once.
* The sender contract: an account session sends its state report, then its usage, with `"final":true` on the last usage report. It never uses kind `dev`.
* `progress` entries are never replaced: the relay and the tool both put only if the key is absent, and a key matches `progresslog.KeyPattern` (`progress/<slug>/entries/<name>.md`) or the relay refuses it for good.
* `get` of an object that is not there exits 1 and says `not found`, with the bucket key as with a token file. The landing (`Cistore.Get`, `JobStore.Get`) reads those words as "no such object" and anything else, a missing bucket among them, as a failed read.
* Exit codes: 0 done (including `exists`), 1 the operation failed, 2 usage, config or a missing key; `progress` and `report` exit 3 for a refusal that will not change (a file that is not an entry or a report, or `serve` said no).

## Avoid
* A caller polling the bucket itself: wait for an object with `cistore wait`.
* Reading the pod records folder from anything but `cistore serve` (proposed).
* A bucket key, token, link or response body in output, logs or errors: `progress` bucket errors name only the operation and HTTP status; `cistore` S3 errors can also name the object key and S3 error code. `presign` and `progress link` deliberately print their signed links.
* Committing the built `cmd/cistore/cistore` binary: it is ignored.
* A bucket credential on a job's pod, except the Factory's separate read-only key for CI records: client mode reads no config or secrets file.

## Removed
None known.

## Quality
* **What matters most:** safety (no secret reaches the bucket), then portability across Windows, Linux and Mac, then simplicity (for `progress`).
* **Evidence a change needs:** for a change to the broker or token path, a trial on a throwaway box shows that `serve` runs as the daemon user, a pod's job file is in a root-only folder the work user cannot read, the pod reaches the broker port and not ssh, an expired token and a reused tailnet key are refused, and no token or key is in the journal, pod output, `/tmp` or `/var/log`.
