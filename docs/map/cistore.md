---
paths:
  - cmd/cistore
  - internal/jobtoken
  - internal/s3
  - internal/secretfile
  - internal/sigv4
  - internal/tsauth
---
# cistore

## What it is
The one program that talks to a project's CI bucket (any S3-compatible service, path-style) and the job broker in front of it. Generic: the names of the keys that hold the bucket's settings come from the project's config (`--config`, default `tools/cistore.toml`), their values from secrets files read afresh at each use, never from the environment. Commands, config and the broker subjects: `cmd/cistore/README.md`.

* Bucket commands: `put`, `put-dir`, `get`, `list`, `sync`, `presign`, `wait`. `put` sends Content-MD5 and stores the sha256 as object metadata; `get` checks the hash before moving the file into place (`objects.go`).
* `serve`: the job broker, beside the nats-server `pod-pool broker-config` configures. It is the only holder of the bucket key on that side. It issues job tokens, signs one-job upload links, relays written events as `cistore.written.<key>`, keeps each job's last report and last usage message, stores progress entries, pod records and a job's usage.
* `token --kind K --job ID --out FILE`: asks `serve` for a token and a one-use Tailscale key with the driver login; the values go only to FILE (mode 0600).
* Client mode (a job's pod, when `CISTORE_JOB_FILE` names a file): `put`, `put-dir`, `report`, `progress`, `needs-you` and `end` go through one session (`session.go`), started hidden in a process group of its own (`detach_*.go`; never `DETACHED_PROCESS`, which would open a window for any program it later starts), that joins the tailnet with the token and holds the broker connection, so the pod holds no bucket credential. `report` and `progress` also take `--token-file F` (a job file's `token` and `broker`): a direct broker connection with no session or tailnet, for a machine where the session's socket cannot be used (FOMO-97).
* `needs-you [--open-file F] -- COMMAND...`: root only; runs a pod's `needs-you sync --bus-stdio` and forwards its requests through the session ([needs-you](needs-you.md)).
* Shared packages: `jobtoken` is the asking side of tokens (also used by `dev-pod up`) and holds `Send`, the direct send with a token file that `report`, `progress` and [model-use](model-use.md)'s `report` share; `s3` and `sigv4` are the few S3 calls and their SigV4 signing; `secretfile` reads the dotenv-style secrets files; `tsauth` is the Tailscale control API's token and single-use key calls (`serve` makes one for each pod; [ci-box](ci-box.md) makes the box's own).

## Runs on
`serve` on the CI box; the bucket commands on any machine with the secrets files; client mode on a rented pod (the session's caller check is Linux's only).

## Used by
The landing daemon's schedules (`internal/landing/store.go`: `sync --only` fills a records folder, `put --if-absent` claims a day) and project jobs that store and fetch artifacts, whoever holds the driver login (`token`, `wait`), and [dev-pod](dev-pod.md) (`up` asks for a pod's token; the guard runs `report`, `progress` and `needs-you` on the pod). The monitor login reads the last reports with `cistore.reports`.

## Touches
The bucket (S3 API), the broker ([pod-pool](pod-pool.md) `broker-config` writes `serve`'s login, the driver login and the issuer seed), the Tailscale API (one key per job, for the pod tag only, through `internal/tsauth`), and `POD_POOL_RECORDS` files.

## Gotchas
* A job token's holder may publish only `cistore.job.<its id>.>`; a `report_kinds` token only `.report` and `.progress`. This rests on the broker's grant, not on `serve`'s list of issued tokens, which a restart empties.
* `serve` keeps its issued ids, written events and reports in memory only; a restart loses them. Its token-signing key rests in `token_key_file`, so tokens survive a restart only when that is set.
* `wait` prints `event SHA` only for an event `serve` relayed for the job's token, and `stored SHA` when the object exists with no event; `stored` is a header anyone holding the bucket key can rewrite, so a caller that needs provenance accepts `event` alone.
* A subject made from a key replaces `/` with `.` and every other byte outside `A-Za-z0-9_-` with `%XX`, so a name can never add a token or a wildcard.
* The session socket's folder is mode 0700 beside the job file: only the job file's owner reaches the session.
* Turning `progress` on first needs a regenerated broker config that lets `serve` subscribe to `cistore.job.*.progress`.
* A pod record is stored once: a key that already holds an object is not written again.
* A report of kind `usage` is held apart from the job's last report, in memory, within the same 8 KB limit, and is never listed by `reports`. A restart loses it.
* A pod's usage goes into its record (`pool.Record.Usage`, beside `report`, written once; its `Why` comes from the report). A job is a pod's when its last non-usage report has kind `dev`, or when its held usage carries the `pod` mark set as that report is dropped first. A pod's usage is never filed under `usage/`; one that goes stale before its record is dropped.
* Any other job's last usage is stored once, with a write-once put, at `<records parent>/usage/<yyyy-mm>/<job>.json` (job from the subject, month from `serve`'s UTC clock). That happens when any report of the job carries top-level `"final":true` (the report envelope's optional `final`) or when its reports are dropped. A failed put is retried on the next pass. With no records folder nothing is stored and it is logged once.
* The sender contract: an account session sends its usage, then a report with `"final":true`, and never uses kind `dev`.
* Exit codes: 0 done (including `exists`), 1 the operation failed, 2 usage, config or a missing key; `progress` and `report` exit 3 for a refusal that will not change (a file that is not an entry or a report, or `serve` said no).

## Avoid
* A bucket key, token, link or response body in output, logs or errors: errors name the operation and the status only.
* Committing the built `cmd/cistore/cistore` binary: it is ignored.
* A bucket credential on a job's pod: client mode reads no config or secrets file.

## Removed
None known.

## Quality
* **Invariants:**
  * A job leaves at most one usage object: the write-once put under `usage/<yyyy-mm>/<job>.json`, with the job from the subject (FOMO-124).
