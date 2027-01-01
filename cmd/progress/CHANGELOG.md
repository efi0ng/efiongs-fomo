# progress changelog

## 0.4.1

- Built with the module's new requirements (age and terminal input, for `ci-box computer`); nothing in what it does changes.

## 0.4.0

Also reads `settings.<identity>.env` from the Factory's secrets folder, after `secrets.<identity>.env` and winning over it; nothing needs to move; on Windows, a name in the checkout's `.env` and two spellings of a name in one file now match in any case.

## 0.3.4

A relative `SETTINGS_FILE` or `SECRETS_FILES` path written in a checkout's `.env` is now read from that checkout's folder, not from the folder the command runs in. Absolute paths and paths set in the environment are as before.

## 0.3.3

Rebuilt with the Factory's updated model list and pinned tool versions (Claude Code 2.1.358, OpenCode 2.6.7); no change in behaviour.

## 0.3.2

No change in what it does: it imports packages that gained the Factory host file's place and reader (`machinedir.HostFiles`, `agentconf.ReadHost`).

## 0.3.1

The shared identity check moved into the secrets package; no change in behaviour.

## 0.3.0

No change in what it does. It is built with the new `fomo-agents` internals, which no longer know PI (`factory.toml` lookup and the placed-tree record are unchanged).

A session of the `progress` log no longer takes its id, harness or model from `PI_SESSION_ID`, `PI_MODEL` and `PI_PROVIDER`; it reads Claude Code's and OpenCode's as before, and a session with none of them is `unknown`.

## 0.2.0

Settings and secrets are read from the Factory's own folder first: the base's `secrets` folder holds `settings.env`, `secrets.env` and `secrets.<FOMO_IDENTITY>.env` (the identity is a name, never a path; `plan new` copies it into a worktree's `.env`). The checkout's `.env`, the files `SETTINGS_FILE` and `SECRETS_FILES` name, and the environment follow, each beating the one before; an empty value is unset and replaces nothing. A set `SETTINGS_FILE` no longer replaces the Factory's file, and `--secrets-file` replaces only the project's `SECRETS_FILES`.

On Windows names match in any case (the environment, `LOCALAPPDATA`); a relative `XDG_CONFIG_HOME` or `XDG_CACHE_HOME` is ignored; a later empty assignment in the same file does not erase an earlier value. The help and README describe this lookup.

## 0.1.0

`progress` is a new tool: it appends a dated note to a plan's progress log, `append --step ISSUE --role ROLE`, reading the note from standard input. A Factory plan's note goes to the plan's folder of the progress bucket (`[progress]` of factory.toml, the same bucket the CI relay writes) as a numbered entry; a project with no `[progress]` writes the file beside the branch. A note is checked before it is written (the relay's key pattern and size limits) and scanned for secrets; a note that fails either is refused and kept in `refused/`. Nothing changes for a project that does not run it.
