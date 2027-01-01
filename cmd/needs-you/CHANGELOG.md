# needs-you changelog

## 0.8.0

- Every broker sign-in is with a key. A credentials file that holds only a password is refused, saying to run `ci-box computer set-up` on a computer.

## 0.7.0

- A broker credentials file may hold a key in place of a password.

## 0.6.1

- Built with the module's new requirements (age and terminal input, for `ci-box computer`); nothing in what it does changes.

## 0.6.0

- A computer's file may leave out both the broker's address and login: both are then taken from the Factory's `ci` folder.
- Signs in with a key where one lies beside the login file.

## 0.5.6

Built with the pool's new `registry_id` of a repository's `image`. Nothing changes in what this tool does.

## 0.5.5

* Built with the pool's new per-repository CPU pod size; nothing it does changes.

## 0.5.4

* Reads a box file or pool file that has repository tables (`[[pods.repository]]`, `[[repository]]`). An older release refuses such a file.

## 0.5.3

Rebuilt with the shared broker-config code; no change in behaviour.

## 0.5.2

No change in what it does: the package it reads broker logins with now also makes a product box's.

## 0.5.1

No change in what it does: it imports packages that gained the Factory host file's place and reader (`machinedir.HostFiles`, `agentconf.ReadHost`).

## 0.5.0

`needs-you` no longer reads PI sessions (`PI_CODING_AGENT_DIR` and `~/.pi/agent` are not read): a terminal that runs PI is left out of `sync`. Claude Code and OpenCode are read as before.

## 0.4.0

The default folders are the Factory's own, under one machine folder (`efiongs-fomo` in the local app data folder on Windows, in the user config folder elsewhere); an older folder is used while it exists and the new one does not. Downloaded programs start afresh in the Factory's cache folder. `AFT_CACHE` and every path setting still win.

## 0.3.18

Starts its programs through the Factory's command starter, so a program started by one with no console window opens none. Nothing else changes.

## 0.3.17

The suite's shared dependency list changed (the Monitor's window libraries were added), which gives every tool a new version number. What this tool does has not changed.

## 0.3.16

No change in what it does: it shares the job service and schedule packages, whose start now carries optional arguments.

## 0.3.15

The pool's lease record can carry a list of issues a run met and a flag that its model spend was not known in full (both optional); nothing in this tool changes in what it does.

## 0.3.14

`watch` waits for an answer it is typing into a session before it ends, so a replaced program no longer cuts a delivery short.

## 0.3.13

* A leased pod refused as busy is reported with its whole reading: host CPUs, load, free CPUs, workers and slowdown.

## 0.3.12

* A leased pod dropped at its ready limit is named with the last read that failed on its own, not with the read the limit cut off (`i/o timeout`).

## 0.3.11

* The questions of a Claude Code tab started through the launcher (`fomo fomo-agents run claude`) on Windows are listed again, and their answers reach the tab.
* A `Settled: <key>` line clears its question also when the agent's message goes on to a tool call (Claude Code, PI and OpenCode). Before, the question stayed listed.

A running `watch` ends when its program is replaced: start it again after installing.

## 0.3.10

Built with the SSH test server as extended for the landing tool's tests (a test helper); nothing changes in this tool.

## 0.3.9

Built with the pod pool's package as changed for landing leases (the request's optional landing fields, the grant's `card` and `running_since`); nothing changes in this tool.

## 0.3.8

Rebuilt with the shared pod `Record` that gained an optional `usage` field; no change in behaviour.

## 0.3.7

Rebuilt with the shared broker package, whose generated config now also carries the `models.login` service (the Monitor serves it to agents). No change in what this tool does.

## 0.3.6

No change in behaviour: unused code found by staticcheck is removed, and a duplicate character in the set trimmed before a plain question is dropped.

## 0.3.5

The shared broker configuration package gained the subject cistore.job.*.progress for cistore serve; nothing changes here.

## 0.3.4

A plain `Settled: <key>` line at the start of a line clears a question as `**Settled:** <key>` does, anywhere outside a code fence; mid-sentence text does not. Replace the program on each computer and pod that runs `watch` or `sync`.

## 0.3.3

The Go module path is now github.com/efi0ng/efiongs-fomo and --version reports the suite as (efiongs-fomo <suite>), after the repository rename.

## 0.3.2

Rebuilt: it shares the pool protocol package, which gained optional `origin` and `ran` fields. No change in behaviour.

## 0.3.1

* Windows: a program `needs-you` runs (`hc`, `gh`) gets no console window, and `watch` starts with a hidden console of its own instead of none, so no console window flashes up while the tab runs (VRL-1052). Replace the program and let `watch` restart (it ends when its executable is replaced).
* `serve`: a dismissal of a question whose source is out of reach (a gone pod, a computer that stopped reporting, so its sessions have ended) takes it off the list at once; it still waits for the source, which clears the question itself if it comes back. A dismissal never collected goes after `answer_hours` with no "not delivered" note. Nothing else clears by itself (VRL-1054). The Droplet's service takes it with the next `ci_box update` or remake.

## 0.3.0

An answer is typed into its session with its key in front (`VRL-989-rules: Drop them`), so an agent with several open questions knows which one it answers; the tool clears that question itself, as before. A question from a session that shares its folder with another (it only goes to its tab) can now be dismissed: the list carries a new `asked` field on an agent's own questions (a pull request, a blocked terminal and a question box are not). Install the new `needs-you` on the service as well as the computers, or that field is dropped on the way.

* OpenCode 2.x sessions are read whole once, then by their newest 200 messages only (one call a tick instead of up to ten); the 2000-message limit is gone. A restart of `watch` reads a session whole again once.

## 0.2.0

Each question has one fixed key, and the owner's typing never clears one. Protocol version is now 2: a source or a service of the older version is refused, so install the new `needs-you` on the service, the owner's computers and the pods together.

* An agent names a question with `**Key:**`, the issue plus one or two words of at most 5 characters each (`VRL-1036-key-form`). With none, the tool derives one: the issue, then the first and last words of the title, each cut to 5 lowercase letters (`VRL-989-keep-rules`, `Q-keep-rules` with no issue). Two questions of one message with one key become `key` and `key-2`.
* A question stays until an answer, a dismissal or `**Settled:** <key>` clears it, whatever the owner types and the agent says in between; asked again under its key it is one line (its title may change, and an answer sent before the change is not typed). `Settled:` names keys (several, split by spaces or commas) on a line of its own, anywhere in a message outside a code fence, with or without the `Needs you` block. A last line that only ends in a question mark, and a marked message whose questions cannot be read, last until the agent's next message, in every session. A title is no longer a way to name a question.
* `needs-you answer` takes `--key` instead of `--title`, and `--dismiss` (instead of `--text`) clears a question without typing anything into its session. An answer or a dismissal is kept at its place in the session's record: it is not forgotten after 7 days, and the question shows again if the agent asks it again later.
* OpenCode sessions are read whole (OpenCode 2.x up to 2000 messages), so an open question older than the last 60 messages is not lost. `persistent_label` is gone from the computer's file (the file is refused with it): every session follows the one rule above.
* `needs-you watch` ends by itself when its program file has been replaced by an install (it compares the file it started from with what is at that path now; a file missing on two checks in a row counts as replaced), so the next start runs the new one.

## 0.1.2

needs-you answers are no longer lost when their question goes. An answer whose question has left its session is kept and shown as not delivered with its text, and one for a question that changed is never typed into the new one. A question box that was answered or dismissed (Claude Code) ends its line, and the line keeps one title while the terminal is also reported as blocked. OpenCode 2.x sessions are read through its background service (`opencode api`), which is never started for it; 1.x still works, and the one that answered last is tried first. A title no longer keeps a stray `**`.

## 0.1.1

needs-you now lists a message that ends with the `**Needs you**` marker even when it holds no `**Question:**` field it can read (for example lettered headings with numbered answers) and does not end in a question mark. It shows as one line titled by the first line after the marker, with the message as its context and the reply box. A persistent (PM) session shows such a message too, though it still reads no plain question lines. A marker block that also has readable questions lists only those.

## 0.1.0

New tool `needs-you`: what waits on the owner, in one list. `needs-you serve --config F` is the service; it answers `needsyou.pc.<computer>.put|collect|confirm`, `needsyou.pod.<pod>.put|collect|confirm`, `needsyou.list` and `needsyou.answer` on the pod pool's broker and keeps everything in its own JetStream bucket, `needsyou`, which only it writes.

* A source (one of the owner's computers, or a pod) sends its whole list of open questions; a question has a session, title, issue, why, options (one recommended), a group (`now`, `later`, `whenever`), when it was asked, where to go and a kind (`question`, `go-to-tab`, `pr`). Text longer than `context_max_chars` is cut; the question is kept.
* Who a request is from is its subject, never its body. A pod's token reaches `needsyou.pod.<its id>.*` only; the owner's computers share one login and each sends under its own name, so neither replaces the other's list or collects its answers.
* The owner reads the merged list (`needsyou.list`) and answers a question by its session, title and revision; an answer to a question that has cleared or changed is refused. The same answer sent twice is one answer. A source collects its answers and confirms each delivery; confirming twice is harmless. An answer is kept until confirmed delivered; one that could not be delivered, or was never collected, keeps its text for `answer_hours` more.
* A source not heard from for `out_of_reach_seconds` is listed as out of reach; a computer's list stays until it sends another; a pod's goes after `pod_list_hours`. State survives a restart of `serve`.
* Config keys, all needed: `out_of_reach_seconds`, `pod_list_hours`, `answer_hours`, `context_max_chars`, `[broker] url` and `credentials_file` (`needsyou.json` from `pod-pool broker-config`).
* `needs-you sync --config F [--only T,...]`, run on one of the owner's computers or on a pod: reads every live `hc` terminal that runs Claude Code, OpenCode or PI (Claude Code by its process id; the others by folder, so two of one program in one folder read "answer in its tab"), sends the source's whole list when it changed or the service lost it, types waiting answers into the session that asked and prints the merged list as JSON. A question is the "Needs you" format at the end of the agent's last message, else a question box or permission prompt (a line that only goes to the tab), else a last message that ends in a question. An owner's own typed prompt clears all of a session's questions; an answer it typed itself clears its own question only; a record it cannot read keeps its questions. It never types into a `blocked` session or an answer twice, and an answer it cannot deliver is confirmed as not delivered with the reason. Pull requests waiting for the owner's approval (read with `gh`, at most once a minute, for the `[prs]` repositories) are lines too, one per PR.
* `needs-you watch --config F` starts `sync` every 10 seconds in the background (one per computer; it goes on when the program that started it closes); `needs-you list` reads the merged list only (the last list and its time when the service is out of reach); `needs-you answer` sends an answer. The computer's file is `source = "pc.<computer>"` (or `pod.<id>`), `state_dir`, `persistent_label`, `[broker]` and `[prs]`.
* On a pod, `sync --bus-stdio` sends its requests as lines on its output and reads the replies from its input instead of connecting to the broker, so the work user never holds the pod's login; the list is not printed then. `cistore needs-you` (below) is the other end.
