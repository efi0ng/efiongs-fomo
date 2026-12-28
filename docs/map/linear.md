---
paths:
  - cmd/linear
  - internal/linear
---
# linear

## What it is
The Factory's Linear client, one Go program with no Python: `linear [--json] <command> [options]`, run as `.fomo-bin/fomo linear` once a project's pin names it. It keeps the commands, options, text output, `--json` data and exit codes of the Python client it replaces, so a caller changes only the command it names. Help is Go's own layout; the commands and their help strings are the same.

* `cmd/linear`: the shell: version, flag parsing, the command table (`commands.go`) and the exit codes: 0 done, 1 an error line (`error: <why>`), 2 a wrong command line.
* `internal/linear`: the logic behind a public API (`Client.Team`, `Show`, `List`, `Create`, ...). Reads: `read.go`, `list.go`. Writes: `write.go` (issues, comments, labels), `project.go` (projects, milestones, relations), `attach.go` (attachments and links), `advisories.go` (`file-advisories`: a dependency check's advisories, as below), `move.go` (another team). `ValidPriority` says whether a name is one of Linear's priorities; the landing daemon checks its settings with it. Files named by `--description-file` and `--body-file`: `files.go`.
* Login (`login.go`): every key comes through the Factory's one lookup ([factory folders](factory-folders.md)): the base's secrets files, the current folder's `.env`, the files `SETTINGS_FILE` and `SECRETS_FILES` name, then the environment, a later layer winning; an empty value is unset.
* Token (`auth.go`): an app login fetches a token and caches it in `linear-token-<client id>.json` (fields `access_token`, `expires_at`) in `state/linear` of the Factory's machine folder (the older `efiongs-fomo-linear` folder while it exists and the new one does not). It is renewed an hour before it expires and once on a 401; the file is written to a temporary name and renamed, and a failed write is silent. The scope is `read,write,app:assignable`.
* `file-advisories FILE --team T [--label L] [--language TOOL=LANGUAGE]` files a dependency check's records (`{"id","package","tool","detail"}` JSON, `govulncheck` is Go): an advisory whose id an open issue of the team names (title, description or first 50 comments, the id with no id character, word or `-`, on either side) is skipped; the rest go, per tool, as a comment on the open issue titled exactly `Deal with <language> dependency advisories` or with a ` YYYY-MM-DD` after it, one issue for each language however many tools found them, else into a new Backlog issue of that title and today's UTC date with `--label`. Nothing is written when nothing is new; a tool with no language, or a Linear that cannot be reached, is exit 1.
* Output: `--json` is Python's `json.dumps(indent=2)`, bytes for bytes (`pyjson.go`), and the keys follow Linear's reply, which follows each query's field order. Text and JSON are UTF-8 on every system.
* Writes keep the Python client's safeguards: `owner` and `me` resolve (`owner` is `LINEAR_OWNER`); a status or priority name is resolved before any write; a file option drops a UTF-8 BOM and refuses a missing, empty or non-UTF-8 file with nothing sent; text given inline and by file together, or a comment with neither, is refused; `create` and `comment` help end with the writing guide in `efiongs-fomo-prose`; a sub-issue takes its parent's project and milestone; `link` sends one attachment request per address and Linear keeps one attachment per issue and address; `project-create` refuses a summary over 255 characters, an unknown team, a partial list of 100 projects and any clash of name (archived ones too, whose URL it prints) before it creates anything; it prints a `Created project` line and the link, and `--json` gives `id`, `name` and `url`.

## Runs on
Windows, Mac and Linux. The check workflow's `platform` job runs its tests on Windows and Mac, and the Linux job with `-race`.

## Used by
Every project's sessions and the package's skills, as `fomo linear`. The `quality` tool reads defects through it and reuses its JSON encoder and decoder ([quality](quality.md)).

## Touches
Linear's API, and the signed upload address Linear returns for `attach`. The per-user token cache, and the login files. It writes no project file.

## Gotchas
* A different scope set replaces the app's tokens: every client of the same app asks for the same three scopes.
* `LINEAR_API_URL` is read from the environment only. Any address but Linear's gets the made-up `stand-in` login (`client.go`), so a real key or token is never read for it or sent to it.
* Error lines keep the Python client's wording, some starting with a capital; they go through the `Error` type (`failf`) so `staticcheck` accepts them without an ignore entry.
* `Client.WithContext(ctx)` binds a copy to a context: a request not yet sent is never sent, and one in flight is cancelled with it. A caller with a time limit (the landing daemon) uses it so a timed-out write cannot land beside its retry.
* `list` has opt-in options the Python client lacks (`--open`, `--all-pages`, `--full`, a repeatable `--label`); without them it is unchanged.
* Linear has a status type of its own for Duplicate (`duplicate`), apart from `canceled`. An open list and `status --with-steps` count it as closed, with Done and Canceled (`closedTypes` in `list.go`); the Python client did not (FOMO-472).
* `move` is newer than the port (FOMO-67), so no Python output binds it. Linear refuses a team change that keeps the old team's labels or status, so `move` reads the issue's whole sub-issue tree and maps every label and status before its first write (a team label goes to the new team's label of the same name or is dropped and named; a status keeps its name, else takes the first status of its type in workflow order, `position`), and a status with neither moves nothing. Linear may move sub-issues with their parent itself: `move` reads each again after the parent's write and moves only those left in the old team. A sub-issue in a third team is left there and named. Once anything has moved, an error line names what moved, so a failed move is never retried blind.
* Linear refuses a large nested query (`Query too complex`): the client's own queries stay small, each list with a `first` limit.

## Avoid
* A team, label or key of any project in the client: the project's own files carry them.
* Printing, logging or committing a login value, or reading the token cache in a test.
* Calling the real Linear from a test: tests use a stand-in server on 127.0.0.1; a test that could reach the command, or expects no key, also removes `LINEAR_CLIENT_ID` and `LINEAR_CLIENT_SECRET` from its environment.
* A project wrapper or re-export of the client: a project's tool that needs Linear runs `fomo linear ...` itself.
* A query's fields in another order than the Python client's: `--json` follows them.

## Removed
None known.

## Quality
* **What matters most:** compatibility with the Python client's output and exit codes, then reliability: no wrong write reaches Linear.
* **Invariants:**
  * Any address but Linear's receives only the made-up stand-in login; no real key or token is read for it or sent to it.
  * Each command's text output, `--json` bytes and exit codes are the Python client's as of the port, except the help layout; the Go tests assert them.
  * A refused file option or `project-create` refusal sends nothing to Linear.
* **Evidence a change needs:** Go tests against the stand-in server for each changed command's request and printed line; a refusal's test asserts that no write was sent.
