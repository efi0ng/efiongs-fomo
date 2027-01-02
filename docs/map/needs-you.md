---
paths:
  - cmd/needs-you
  - internal/needsyou
---
# needs-you

## What it is
One list of what waits on the owner, and the owner's answers carried back to the agents. One program, `cmd/needs-you`; its TOML file (`--config`) is the service's or a computer's. The header of `cmd/needs-you/main.go` shows both.

* `serve`: the service (`internal/needsyou`). Each source (an owner's computer, `pc.<computer>`, or a pod, `pod.<id>`) sends its whole list of open questions; the service merges them, takes answers, and a source collects its answers and confirms each delivery. It is the only writer of its bucket `needsyou`. Who a request is from is the subject it was sent on, never a field: a pod's token reaches only `needsyou.pod.<its id>.*`.
* `sync`: on a computer or pod, reads every live session of `hc` (Claude Code and OpenCode, `internal/needsyou/local`), works out what each waits on the owner for, sends this source's list when it changed, types waiting answers into the sessions that asked, and prints the merged list as JSON. `watch` runs it in the background; `list` reads the merged list; `answer` sends one answer (or `--dismiss`).
* The agent's side is only a message format (`local/format.go`): a `**Needs you**` marker, then `**Question A:**` blocks with `**Key:**`, `**Why:**`, `**Later:**`, numbered options (`(recommended)` marks one) and `Settled: <key>` lines. A `Settled` line counts in any text of a message; a question counts only when the message ends in that text, not when a tool call follows. Nothing enforces the format: a message that ends in a question shows as a plain line.
* Clearing: only an answer, a dismissal or `Settled:` clears a question; the owner typing in the tab and agent messages clear nothing. A clearing is kept at its place in the record (`answers.json` `cleared`), not pruned with the 7-day delivery memory, so a later ask under the same key shows again.
* Answers carry the question's key and revision, so a late one is never taken for another's. A repeat is one delivery; no answer is sent by itself (owner, 2026-12-11); delivery does not re-check the title on the computer, the service's revision does. An answer that cannot be delivered keeps its text, shows "not delivered", and goes after `answer_hours` more. A dismissal whose source is out of reach clears the line at once (the source clears it if it comes back).
* `[prs]` in a computer's file lists pull requests that wait on the owner's approval, read with `gh`.
* `internal/needsyou/relay`: on a pod, `sync --bus-stdio` writes each broker request as a line and reads the reply from its input, so the work user never holds the pod's login or a broker connection (see below).
* A computer's file that sets neither `[broker]`'s `url` nor its `credentials_file` (and no `--credentials`) takes both from the Factory's `ci` folder (`pod-pool.toml`, and `owner.json` or this computer's `owner.nk`; `local/ci.go`). One of the two set by hand gets no default beside it.

## Runs on
`serve` on the CI box. `sync`, `watch`, `list` and `answer` on each of the owner's computers (Windows, macOS, Linux) and, as the work user, on a dev pod.

## Used by
The owner's computers; the dev pod's guard ([dev-pod](dev-pod.md)), which runs `cistore needs-you -- needs-you sync --bus-stdio ...` as root.

## Touches
The pool's broker and the `needsyou` bucket (logins from `pod-pool broker-config`, see [pod-pool](pod-pool.md): `needsyou.json` is the service's; `owner.json` is the owner's login, which each computer signs in to with its own `owner.nk`), `hc` and the harnesses' own session records, `gh`, and a `state_dir` for locks and what was typed (default `state/needs-you/<source>` in the Factory's machine folder, [factory folders](factory-folders.md)). On a pod, [cistore](cistore.md)'s session. On an owner's computer every agent runs as the owner's user, so nothing can prove who answered; agents are trusted (owner, 2026-12-11).

## Gotchas
* The protocol is 2: a binary of another version is refused, so the service, the computers and the pods take a new one together. After installing, restart long-running sessions and the PM: old-format questions come back as lines, and old `Settled: <title>` lines no longer clear.
* Only the source can tell a delivered answer from a lost one, so the service keeps an answer whose question went until the source confirms it.
* A remade box loses an answer not yet delivered, cuts off running pods and makes new broker keys. A session that works in another account or machine through `dev-pod` loses its short-lived login and needs a new session. The broker keeps its tailnet name, so a computer in `computers.toml` signs in with its own keys and changes nothing (one whose files still hold a number runs `ci-box computer set-up` once); a computer not listed cannot sign in until it is added; a box updated in place has the service and no login, and stays idle until `ci-box start`.
* On Windows `watch` has a hidden console of its own, never `DETACHED_PROCESS`, and every program it runs (`hc`, `gh`) starts with a no-window flag: with no console, each would open a visible window.
* A harness must be its terminal's foreground program: a wrapper script hides the session from the reader.
* Claude Code writes a question box's record only when it closes; until then the line comes from `hc`'s `blocked`.
* OpenCode 2 is read through its service (`opencode api`), after `opencode service status`, as `api` would start a stopped one; OpenCode 1 through `opencode db`.
* Two sessions of OpenCode in one folder cannot be told apart: the line says "answer in its tab" and its `where` lists every candidate.
* `go test -race` needs a C compiler, which a pod lacks: the race tests run in the PR check.
* On a pod the file needs no `[broker]` and the output is not the list: the request lines go to `cistore`, root's session, which sends them under the pod's own job.
* A pod's list goes `pod_list_hours` after it was last heard from; a source not heard from for `out_of_reach_seconds` is shown as out of reach; an answer not delivered is given up after `answer_hours` and then kept.
* `ExecRunner` removes `HC_TERMINAL_ID` from the environment of `hc`: left set, `hc send` wraps the answer as another agent's note and the session would not take it as the owner's.
* Typing an answer into a session may wait up to a minute on the owner's unfinished draft (`watch` runs `sync` in the background so a draft holds up nothing else).
* Only sessions `hc` lists are seen.
* Claude Code names its session record by its own process id. On Windows a launcher (`fomo`, `fomo-agents run`) stays in the foreground above it, so `sync` looks through the processes below when the foreground one has no record; elsewhere the launcher replaces itself. OpenCode is found by folder, so a launcher does not matter to them.
* Exit codes: 0 done, 1 failed, 2 usage or config.

## Avoid
* A source named in a request body: the subject names it, and the broker's login rights decide which subjects a login may use.
* Giving a pod's login the answer subject: an answer goes through the broker, never another way back.

## Removed
The PI reader (`internal/needsyou/local/pi.go`): a PI session is no longer listed.

## Quality
**What matters most:** reliability (an answer is delivered once, to the question it was for, or says it was not), then maintainability (one list, one writer).
* Evidence a change here needs: the round trip through a real `nats-server` and a real session, and a mutation that turns each must-catch test red.
