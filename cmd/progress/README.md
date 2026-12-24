# progress

Keeps a plan's progress log in the project's bucket, so no log is on a branch.

```
progress append --step KEY --role ROLE [--plan SLUG] [--checkout WORKTREE] [--model M] [--config FILE] [--secrets-file FILE]... < text
progress show PLAN [--session ID] [--config FILE] [--secrets-file FILE]...
progress link PLAN [--config FILE] [--secrets-file FILE]...
progress --version
```

`append` writes one note and prints its key, `progress/<slug>/entries/<UTC ms>-<step>-<role>-<6 hex>.md`. The slug is `--plan`, else the checkout's branch `wip/<slug>`, and must be 1 to 100 lower-case letters, digits and `-`; the head is that checkout's, `unknown` when git cannot say. The stored text is a header of two lines, a blank line and the note:

```
## 2026-12-13T16:16:39.972Z | step STEP-1 | executor
session <id> | harness <name> | model <m> | head <12-character commit>

<the note>
```

The session id is the harness's own (`CLAUDE_CODE_SESSION_ID`, `PI_SESSION_ID`, `OPENCODE_SESSION_ID`), else `proc-<hash>` of the first ancestor process that is no shell, no `fomo` launcher and not `progress`, else `unknown`; no transcript is read. The model is `PI_PROVIDER/PI_MODEL`, else `--model`, else `unknown`.

The whole note is scanned with `gitleaks` (on the path; stdin, `--ignore-gitleaks-allow`; exit 2 is a finding, any other failure a failed run). Its JSON report is read from standard output in memory and never printed, logged or kept: it holds the secrets. Each finding is replaced by `[REDACTED]`, the writer is told how many and never what, and a scan that cannot run refuses the note. A note is at most 16 KB with its header; a step or role is at most 32 letters, digits and `-`.

Where it writes, in this order: the spool folder the dev-pod settings name (`[progress] spool`), where that folder exists (a pod's guard scans and sends it); else, with `FOMO_PROGRESS_TOKEN_FILE` (a report-only relay token), a spool beside the token that it sends oldest first through `cistore progress --token-file` (each spool file is scanned and redacted again before it is sent, and a scan that cannot run keeps it; the relay is given the token file's path, never the token; what cannot be sent waits for the next `append`; a file the relay refuses for good moves to `refused/`, and `append` exits 1 when that is this note); else a put only if the key is absent, with the writing key (`append` reads nothing first). An entry is never changed or deleted once written: write a new one that corrects it.

A spool file is `{key, text}` as UTF-8 JSON, written aside as a dot-named `.part` file and linked into place whole, so a reader that ignores names starting with a dot sees it whole or not at all.

`show` prints the plan's notes in key order (each as stored, one newline between them), read with the read-only key; `--session` keeps one session's. `link` stores the composed log once as `progress/<slug>/snapshots/<ms>.md` and prints a 24-hour signed link to it on standard output, and nothing when the plan has no notes.

## Settings

The `[progress]` table of the project's `factory.toml` (`--config`, else the nearest one upward from the working folder; never the `--checkout`'s, which gives only the branch and the head). Every path is inside the project.

| Key | Meaning |
| --- | --- |
| `write` | the bucket config file (cistore's format: a `[keys]` table naming the secrets' keys) of the writing key; `append` and `link` |
| `read` | the same for the read-only key; `show` |
| `dev_pod` | the dev-pod settings file, whose `[progress] spool` is the pod's spool folder |
| `folder` | the bucket's folder that holds the logs, where the relay stores them (none when left out) |
| `cistore` | the program that relays a spool, with its leading arguments (`cistore` on the path when left out) |

The key values come from the shared lookup, a later layer winning and an empty value counting as unset: the Factory's secrets folder (`settings.env`, `secrets.env`, `secrets.<FOMO_IDENTITY>.env`), the current folder's `.env`, the project's files (`SETTINGS_FILE`, then `SECRETS_FILES`) and the process environment. `--secrets-file` (repeatable, a later one wins) replaces only the files `SECRETS_FILES` names.

Exit status: 0 written or printed, 1 refused or not written, 2 a wrong command line or unusable settings.
