---
paths:
  - cmd/pages
  - internal/pages
---
# pages

## What it is
The Factory's pages client, one Go program with no Python: `pages publish FILE --to ISSUE/NAME.html|.md`, `pages remove ISSUE/NAME.html`, `pages list [ISSUE]`, run as `.fomo-bin/fomo pages` once a project's pin names it. It publishes an agent page to the project's pages repository and prints its link as the last line. It keeps the Python client's links, `list` and `Removed <link>` lines, `error:` and `not published:` prefixes, refusals and exit codes; help is Go's own layout.

* `cmd/pages`: the shell: version (`pages vX (efiongs-fomo <tag>)`), flag parsing (the option may follow the file), the exit codes: 0 done, 1 a bad request (`error: <why>`), 2 a wrong command line, 3 nothing published (`not published: <reason>`, then the file's absolute path for `publish`, never a link).
* `internal/pages`: `settings.go` (`efiongs-fomo-pages.toml`, found from the current folder upward: `team`, `repository`, `base`, optional `credential_helper`; a missing `repository` or `base` is read from the machine's `PAGES_REPOSITORY` and `PAGES_BASE` through `secretfile.Resolve` with the settings file's folder as checkout, a file value winning and a file with all values never reading the machine), `credential.go` (the built-in helper), `names.go` (name rules, the issue key's team), `git.go` and `pages.go` (shallow clone with `--depth 1`, commit with a pathspec so only the named page is committed, push, retry; commits use the fixed identity `efiongs-fomo-pages <pages@localhost>`), `scrub.go` (output scrubbing).
* A name is `ISSUE/NAME` with letters, digits and `. _ -`, no trailing dot, no Windows device name, `.html` or `.md` only; it is refused (exit 1) before any clone. The team folder is the issue key's (`ABC-12` is `ABC/`); any other name, and `list` with no issue, use the settings `team`.
* `{checkout}` in the helper is the settings file's folder, posix-quoted: git runs the helper through its own shell on every system. `{python}` is not filled; a helper that names it exits 3.
* The Factory's clone tracks a settings file with only `team`; the private repository and address come from the Factory's `settings.env`. A missing one is `not published: efiongs-fomo-pages.toml lacks <keys>; set PAGES_REPOSITORY and PAGES_BASE in the Factory's settings.env` (exit 3, the file's path, never a value). The machine fallback applies only to an omitted or empty key: a present non-text value (for example `repository = 5`) is refused by name the same way. Another machine that starts a Factory pod needs the two keys in its own `settings.env` ([dev-pod](dev-pod.md) sends them).
* With no `credential_helper` key and a github.com repository, the helper is the program's own hidden `credential` subcommand (`--repo`, `--settings-from`): it answers only `get` for https github.com, with a token of the GitHub App for that repository alone. A named helper or `credential_helper = false` is kept; another host gets none.
* Git runs with an emptied `credential.helper` and `core.askPass`, the settings' helper as the only one, no `GIT_*` from the caller and no prompt. A push refused with "rejected", "non-fast-forward" or "fetch first" is made again on a fresh clone, up to 5 times, never forced; any other push failure exits 3. An unchanged page succeeds with no commit.

## Runs on
Windows, Mac and Linux. The check workflow's `platform` job runs its tests on Windows and Mac, and the Linux job with `-race`.

## Used by
Every project's sessions, as `fomo pages`, and the package's pages skill. [ci-box](ci-box.md)'s set-up reads the release clone's settings file `repository`, else the box's own setting its `[pages] repository_setting` names, for the box's pages pull; it does not use the machine lookup. Its status links host follows the lookup of `PAGES_BASE`.

## Touches
The project's pages repository (a shallow clone and a push, in a temporary folder). It writes no project file.

## Gotchas
* Output is scrubbed by pattern: the pages repository (its address and `owner/name`, shown as `<repository>`, also in the `credential` subcommand's error, so the App's installation label never reaches stderr; page links built from `base` are untouched), the user part of an address, the helper command, `Authorization`/`Bearer`/`Basic` values and GitHub token forms.
* A link along the destination in the clone is refused (exit 3): Git for Windows checks links out as plain files, so that test runs on Linux and Mac only.
* `list` never reads outside the clone: a link along `<team>` or `<team>/<issue>` lists nothing (exit 0), where the Python client listed files outside the clone. Kept on purpose (a refusal would add an error the Python client never had); a link to a file inside the folder is listed by name. `remove` and `publish` refuse a link (exit 3).
* A settings file that is not valid UTF-8 gives `not published` (exit 3) and the page's file is printed for attaching; this replaces the crash the owner accepted (2026-12-11).
* With the pages box stopped no page opens and nothing is lost: the repository holds every page. Old pages stay until removed with the client.
* Accepted (owner, 2026-12-11): a base URL with credentials prints them in the link; `credential_helper = false` silently disables authentication instead of being refused.
* The credential test uses `cat` as the helper, which Git for Windows provides to its own shell.

## Avoid
* A page name or settings value that leaves its folder.
* A page on a public host, or `tailscale funnel` for it: pages are served only over the tailnet ([ci-box](ci-box.md)).
* A project's name, address or token in the code, its tests or a tracked file: the machine's settings or a project's own settings file carry them.
* Forcing a push, or passing a caller's `GIT_*` variable or the machine's own credential helper to git.

## Removed
None known.

## Quality
* **What matters most:** no wrong write reaches the pages repository, and no credential reaches the output.
* **Invariants:**
  * A page is written or removed only under `<team>/<issue>/` of the clone; a bad name exits 1 before any clone, a link along the destination exits 3 with nothing pushed.
  * No credential reaches stdout or stderr, also when a push fails and when the caller set git tracing.
  * Git signs in only with the settings' helper: the caller's `GIT_*` variables and the machine's own credential helpers never reach it.
  * A refused push is retried on a fresh clone and keeps the other pages; it is never forced.
* **Only the owner checks:** a page opens on the owner's devices and a request from another tailnet login is refused.
* **Evidence a change needs:** Go tests against a local bare repository for each changed outcome above, on the Linux job and the `platform` job.
