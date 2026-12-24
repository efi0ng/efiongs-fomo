---
paths:
  - cmd/needs-you
  - internal/needsyou
---
# needs-you

## What it is
One list of what waits on the owner, and the owner's answers carried back to the agents. One program, `cmd/needs-you`; its TOML file (`--config`) is the service's or a computer's. The header of `cmd/needs-you/main.go` shows both.

* `serve`: the service (`internal/needsyou`). Each source (an owner's computer, `pc.<computer>`, or a pod, `pod.<id>`) sends its whole list of open questions; the service merges them, takes answers, and a source collects its answers and confirms each delivery. It is the only writer of its bucket `needsyou`. Who a request is from is the subject it was sent on, never a field: a pod's token reaches only `needsyou.pod.<its id>.*`.
* `sync`: on a computer or pod, reads every live session of `hc` (Claude Code, OpenCode and PI, `internal/needsyou/local`), works out what each waits on the owner for, sends this source's list when it changed, types waiting answers into the sessions that asked (as an ordinary prompt, never into a `blocked` terminal), and prints the merged list as JSON. `watch` runs it every 10 s in the background, one per computer; `list` reads the merged list (the last list with its time when the service is out of reach); `answer` sends one answer (or `--dismiss`).
* The agent's side is only a message format (`local/format.go`): a `**Needs you**` marker, then `**Question A:**` blocks with `**Key:**`, `**Why:**`, `**Later:**`, numbered options (`(recommended)` marks one) and `Settled: <key>` lines. A `Settled` line counts in any text of a message; a question counts only when the message ends in that text, not when a tool call follows. Nothing asks the agent anything, and nothing enforces the format: a message that ends in a question shows as a plain line; a marked message with nothing readable shows as one line titled by its first words, with its last 1200 characters; a block with some readable questions lists only those, and one inside a code fence is not read. The list's `asked` field marks an agent's own questions, not PR, blocked or question-box lines. A permission prompt or question box is a line that only goes to the tab.
* Keys: a question without `**Key:**` gets a derived one (the issue its title names, else `Q`, then the title's first and last words, 5 letters each); two with one key in a message become `key`, `key-2`; a key-less question of a later message with the same derived key replaces the older line.
* Clearing: only an answer, a dismissal or `Settled:` clears a question; the owner typing in the tab and agent messages clear nothing, and nothing is cleared or sent by itself (owner, 2026-12-11). A plain `?` line and an unreadable marked message last until the agent's next message. A clearing is kept at its place in the record (`answers.json` `cleared`), not pruned with the 7-day delivery memory, so a later ask under the same key shows again. A PR's line clears when GitHub shows it approved. The computer's file takes no `persistent_label` (refused).
* Answers carry the question's key and revision, so a late one is never taken for another's; the service's key is digest(session, key) and the revision covers title, kind, issue, why and options. A repeat is one delivery; delivery does not re-check the title on the computer, the service's revision does. `--dismiss` is an answer with no text and types nothing; a pod's login never sends an answer. Only an agent's own question (`asked`) can be dismissed; the source refuses a PR, blocked or question-box line. An answer that cannot be delivered keeps its text, shows "not delivered", and goes after `answer_hours` more. A dismissal whose source is out of reach clears the line at once (the source clears it if it comes back); one never collected goes after `answer_hours` with no "not delivered" note.
* `[prs]` in a computer's file lists pull requests that wait on the owner's approval, read with `gh`.
* `internal/needsyou/relay`: on a pod, `sync --bus-stdio` writes each broker request as a line and reads the reply from its input, so the work user never holds the pod's login or a broker connection (see below).

## Runs on
`serve` on the CI box. `sync`, `watch`, `list` and `answer` on each of the owner's computers (Windows, macOS, Linux) and, as the work user, on a dev pod.

## Used by
The owner's computers; the dev pod's guard ([dev-pod](dev-pod.md)), which runs `cistore needs-you -- needs-you sync --bus-stdio ...` as root.

## Touches
The pool's broker and the `needsyou` bucket (logins from `pod-pool broker-config`, see [pod-pool](pod-pool.md): `needsyou.json` is the service's, `owner.json` the one the owner's computers share, kept on the computer that ran `ci-box start`), `hc` and the harnesses' own session records, `gh`, and a `state_dir` for locks and what was typed (default `state/needs-you/<source>` in the Factory's machine folder, [factory folders](factory-folders.md); the older `needs-you/<source>` in the user's cache folder while it exists and the new one does not). On a pod, [cistore](cistore.md)'s session. On an owner's computer every agent runs as the owner's user, so nothing can prove who answered; agents are trusted (owner, 2026-12-11).

## Gotchas
* The protocol is 2: a binary of another version is refused, so the service, the computers and the pods take a new one together. After installing, restart long-running sessions and the PM: old-format questions come back as lines, and old `Settled: <title>` lines no longer clear. `watch` ends when its program file is replaced.
* Only the source can tell a delivered answer from a lost one, so the service keeps an answer whose question went until the source confirms it; a pod's goes unsaid when its whole list expires.
* A remade box loses an answer not yet delivered, cuts off running pods and makes new broker logins (`owner.json` again); a box updated in place has the service and no login, and stays idle until `ci-box start`.
* On Windows `watch` has a hidden console of its own, never `DETACHED_PROCESS`, and every program it runs (`hc`, `gh`) starts with a no-window flag: with no console, each would open a visible window.
* A harness must be its terminal's foreground program: a wrapper script hides the session from the reader.
* Claude Code writes a question box's record only when it closes; until then the line comes from `hc`'s `blocked`.
* OpenCode 2 is read through its service (`opencode api`), after `opencode service status`, as `api` would start a stopped one; OpenCode 1 through `opencode db`. A session is read back to its start the first time, then by its newest 200 messages a tick, the rest cached in memory; it reads back again when the session moved on by more than a page, and after a restart of `watch`.
* Two sessions of OpenCode or PI in one folder cannot be told apart: the line says "answer in its tab" and its `where` lists every candidate.
* `go test -race` needs a C compiler, which a pod lacks: the race tests run in the PR check.
* On a pod the file needs no `[broker]` and the output is not the list: the request lines go to `cistore`, root's session, which sends them under the pod's own job.
* A pod's list goes `pod_list_hours` after it was last heard from; a source not heard from for `out_of_reach_seconds` is shown as out of reach; an answer not delivered is given up after `answer_hours` and then kept.
* `ExecRunner` removes `HC_TERMINAL_ID` from the environment of `hc`: left set, `hc send` wraps the answer as another agent's note and the session would not take it as the owner's.
* Typing an answer into a session may wait up to a minute on the owner's unfinished draft (`watch` runs `sync` in the background so a draft holds up nothing else).
* Only sessions `hc` lists are seen.
* Claude Code names its session record by its own process id. On Windows a launcher (`fomo`, `fomo-agents run`) stays in the foreground above it, so `sync` looks through the processes below when the foreground one has no record; elsewhere the launcher replaces itself. PI and OpenCode are found by folder, so a launcher does not matter to them.
* Exit codes: 0 done, 1 failed, 2 usage or config.

## Avoid
* A source named in a request body: the subject names it, and the broker's login rights decide which subjects a login may use.
* Giving a pod's login the answer subject: an answer goes through the broker, never another way back.

## Removed
None known.

## Quality
**What matters most:** reliability (an answer is delivered once, to the question it was for, or says it was not), then maintainability (one list, one writer).
* An answer is typed only while its question's key and revision still match; a reworded title keeps its line and changes the revision.
* Evidence a change here needs: the round trip through a real `nats-server` and a real session, and a mutation that turns each must-catch test red.
