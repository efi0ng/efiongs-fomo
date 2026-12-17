---
paths:
  - cmd/pod-login
---
# pod-login

## What it is
The receiver on a target (a pod or an account machine) for the ChatGPT login a Monitor pushes. One program, `cmd/pod-login`:

* `pod-login`: reads one JSON object `{"harness","access"}` on standard input and writes both stores, whichever harness it names: PI's `~/.pi/agent/auth.json` (the `openai` entry as an API key; other entries kept; the file replaced whole, `pi.go`) and OpenCode's `credential` row for `openai` (`opencode.go`). It prints one line per store (`pi: written`, `opencode: created|updated|<reason>`), never a token.
* `pod-login prepare-opencode`: runs `opencode models --standalone` once so OpenCode makes its database where the session did not need it; a later push then fills the row.
* `pod-login --version`.

Exit 0 done; 1 refused or the payload's own harness's store failed (the other store's failure is one line); 2 input that is not one JSON object, or usage.

## Runs on
A Linux pod, placed by [dev-pod](dev-pod.md) like `model-use`, and a Windows or Linux account machine reached by ssh. Paths come from the user's home; OpenCode's database from `XDG_DATA_HOME`, else `~/.local/share`. Pure Go, no cgo (`modernc.org/sqlite`).

## Used by
The dev pod's login delivery and the Monitor's renewals, over ssh with the payload on standard input (never a command line).

## Touches
PI's `auth.json` and OpenCode's `opencode.db` (the `credential` table), in the user's home.

## Gotchas
* The row carries a placeholder refresh token and client id and an expiry ten years off: the target cannot renew, and OpenCode must never attempt a refresh. The Monitor sends the next token before this one lapses.
* The Factory's own row (`cred_pushedlogin`) is updated, never added twice; OpenCode's own `openai` rows are made inactive, never overwritten. A missing database or a `credential` table of another shape is refused, never created or changed.
* A running OpenCode reads the row again at each request; PI re-reads `auth.json` when it changes.
* `-race` needs cgo, so the race run is in CI only; the `platform` job runs this package ([quality-profile](quality-profile.md)).

## Avoid
* A token in output, an error, a record or a command line: errors name a store and an error kind, never a value; the payload comes on standard input.
* Creating OpenCode's tables here: `prepare-opencode` lets OpenCode make its own.

## Removed
None known.

## Quality
* **Invariants:**
  * No token reaches standard output or an error, whatever fails (FOMO-163).
  * A payload with no token or an unknown harness, or input that is not one JSON object, writes nothing (FOMO-163).
  * After a push exactly one `openai` row is active in OpenCode's database, and it is the Factory's own (FOMO-163).
  * PI's other `auth.json` entries are kept; a file that is not a JSON object is left as it is (FOMO-163).
