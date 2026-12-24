---
paths:
  - cmd/model-use
  - internal/prices
  - internal/sessionusage
  - internal/jsonread
  - internal/passreading
---
# model-use

## What it is
Reports what the model harnesses on a machine (Claude Code, PI, OpenCode) have used, read from the files each keeps under a home folder. One program, `cmd/model-use`, five commands. Claude Code's and OpenCode's usage is read by one package, `internal/sessionusage` (JSON helpers in `internal/jsonread`); the program adds PI's reader and what only a pod guard needs:

* `status`: one short JSON line for a pod guard's report (`status.go`).
* `sessions`: each top-level session changed since a given time, for an account reader, with `models` and `model_days`, a `now` and a `present` list per harness (null for a harness that could not be listed). Only changed sessions are opened (`sessions.go`).
* `usage`: one JSON line `{"v":1,"kind":"usage","models","days","unreadable"}`: input, output, cache-read and cache-written counts and `usd`, by model and by UTC day (`usage.go`).

* `pass --data DIR [--watch]`: one JSON line, the whole spend of an OpenCode data folder with its subagents' and summaries' sessions (`pass.go`, `internal/passreading`). With `--watch` it prints again whenever the figure changes. A folder it cannot read in full prints nothing and exits 1.
* `report --token-file F --cache C`: the account reporter a target session's launcher starts (`report.go`, `account.go`). Every 60 s it reads the harnesses in-process, merges into one account cache under a file lock with atomic replace (two sessions lose and double-count nothing), and sends state (kind `account`) then usage (kind `usage`) through the broker with `jobtoken.Send`. When its input closes it sends idle, then usage with `final:true`, within 60 s, and stops. It detaches from the terminal, so Ctrl-C does not stop it first.

Flags name the project's files (`--harness-file`, `--paid-env-file` with `--paid-key`, `--process`, `--known`, `--held`, `--home`); a flag left out means "not known". `--known` and `--held` read files: a missing file is empty, an unparsable one exits 1. The price list is built in (`internal/prices`, `prices.json`); `--prices` replaces it.

## Runs on
A pod (Linux; `up` places it at `/usr/local/bin/model-use`) and an account machine. Pure Go, no cgo: OpenCode's database is read through `modernc.org/sqlite`. `processRuns` reads `/proc` and is false off Linux.

## Used by
`review` uses the price list and its arithmetic (`internal/prices`) to price OpenCode's steps, places `model-use` on its pod and reads each OpenCode pass's spend with `pass` ([review](review.md)). The pod guard's `[report] usage` and `status` commands, and a target session's launcher (`report`) ([dev-pod](dev-pod.md)); its `usage` line is kept and stored by [cistore](cistore.md).

## Touches
The harnesses' session files and OpenCode's database, read only.

## Gotchas
* A read-only open of a live WAL database can write only the rebuildable `-shm` index, never the database or its `-wal`.
* `-race` needs cgo, so the race run is in CI only; the `platform` job runs this package ([quality-profile](quality-profile.md)).
* An unreadable `--prices` gives an empty list: every model is unpriced, never a false 0.
* An OpenCode session counts its database total, split by model and day from its messages; what no message holds counts at the session's model on its start day. A forked session counts its own total only (with no model it keeps the cost written), and the messages never add to the row: past it they are cut to it.
* A Claude Code session adds the last `cost-state` line of its file (read by its name, never by version) beyond its messages: subagents and unwritten calls. With no readable line, or a damaged one, the messages alone count; a subagent message written after a resumed run began is not in that total; one session id in two project folders is one session. So if Claude Code drops it the figures fall about 10% with no error.
* A usage that adds up several requests (an OpenCode fork's total or a session's rest, a Claude Code total's excess) is `Summed`: never priced at a model's `long_prompt` rates, which apply to one request. OpenAI's 30-minute cache-write rate is in `cache_write_5m` and its 12-hour one in `cache_write_1h`; PI and OpenCode give one cache-write count with no duration, read as the shorter kind.
* The `usage` line is capped at 8000 bytes (the guard drops past 8192): past it `days` is emptied with `"days_dropped":true`, then `models` with `"models_dropped":true`.
* The harness file names the current harness: its turn and `stopped` are read, never another harness's; the harness whose files changed last decides only when the file is missing or names an unknown harness.
* A damaged Claude usage line, a half-written last one too, makes the cost unknown (null) until a later read finds it whole. A Claude message id counts once: in the session whose first message is earliest, then whose first usage message is, then the lower session id.
* The model use adds up every harness on the pod by provider: `claude-*` is Anthropic, `gpt-*` and `o<digit>` OpenAI, any other name `other`. Each provider and day entry is marked plan use (a subscription) or money: Anthropic is plan use, `other` is money, OpenAI is money only when the paid-key file names the paid key (`planUse` in `cost.go`). Every estimate is kept, plan use included (owner, 2026-12-14).
* OpenCode's turn ends only with an `idle` message, so a permission prompt left unanswered reads as working. An OpenCode session's change is read from its rows' update times, never a file's time.

## Avoid
* Reading Claude Code's unwritten calls with code that depends on a Claude Code version or a fragile format.
* A second reader of OpenCode's or Claude Code's session usage in another tool: use `internal/sessionusage`.
* A price of 0 for a model with no price: it is `null` and listed in `unpriced`.

## Removed
None known.

## Quality
* **Invariants:**
  * A harness that ran and cannot be read gives null `usd`, never 0 (FOMO-124).
  * Each Claude message id counts once across project folders and resumed transcripts, against `known` owners too (FOMO-124).
  * Reading OpenCode's database changes neither the database nor its `-wal` (FOMO-124).
  * A Claude Code session's own total adds only what its messages lack, and nothing when another session owns its messages.
  * A model's `usd` in `usage` and `sessions` is null exactly when the model is in `unpriced`; counts are always kept (FOMO-124).
  * A pod's usage report follows the harness its session started, whichever harness's files changed last.
  * The report keeps each provider's estimated cost, marked plan use or money; the Monitor counts only money.
