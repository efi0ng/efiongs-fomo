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
* The agent's side is only a message format (`local/format.go`): a `**Needs you**` marker, then `**Question A:**` blocks with `**Key:**`, `**Why:**`, `**Later:**`, numbered options (`(recommended)` marks one) and `Settled: <key>` lines. A `Settled` line counts in any text of a message; a question counts only when the message ends in that text, not when a tool call follows. Nothing asks the agent anything.
* `[prs]` in a computer's file lists pull requests that wait on the owner's approval, read with `gh`.
* `internal/needsyou/relay`: on a pod, `sync --bus-stdio` writes each broker request as a line and reads the reply from its input, so the work user never holds the pod's login or a broker connection (see below).

## Runs on
`serve` on the CI box. `sync`, `watch`, `list` and `answer` on each of the owner's computers (Windows, macOS, Linux) and, as the work user, on a dev pod.

## Used by
The owner's computers; the dev pod's guard ([dev-pod](dev-pod.md)), which runs `cistore needs-you -- needs-you sync --bus-stdio ...` as root.

## Touches
The pool's broker and the `needsyou` bucket (logins from `pod-pool broker-config`, see [pod-pool](pod-pool.md)), `hc` and the harnesses' own session records, `gh`, and a `state_dir` for locks and what was typed (default `state/needs-you/<source>` in the Factory's machine folder, [factory folders](factory-folders.md); the older `needs-you/<source>` in the user's cache folder while it exists and the new one does not). On a pod, [cistore](cistore.md)'s session.

## Gotchas
* On a pod the file needs no `[broker]` and the output is not the list: the request lines go to `cistore`, root's session, which sends them under the pod's own job.
* A pod's list goes `pod_list_hours` after it was last heard from; a source not heard from for `out_of_reach_seconds` is shown as out of reach; an answer not delivered is given up after `answer_hours` and then kept.
* `ExecRunner` removes `HC_TERMINAL_ID` from the environment of `hc`: left set, `hc send` wraps the answer as another agent's note and the session would not take it as the owner's.
* Typing an answer into a session may wait up to a minute on the owner's unfinished draft (`watch` runs `sync` in the background so a draft holds up nothing else).
* Only sessions `hc` lists are seen.
* Claude Code names its session record by its own process id. On Windows a launcher (`fomo`, `fomo-agents run`) stays in the foreground above it, so `sync` looks through the processes below when the foreground one has no record; elsewhere the launcher replaces itself. PI and OpenCode are found by folder, so a launcher does not matter to them.
* Exit codes: 0 done, 1 failed, 2 usage or config.

## Avoid
* A source named in a request body: the subject names it, and the broker's login rights decide which subjects a login may use.

## Removed
The PI reader (`internal/needsyou/local/pi.go`): a PI session is no longer listed.

## Quality
Not assessed.
