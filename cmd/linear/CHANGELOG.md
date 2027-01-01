# linear changelog

## 0.6.1

- Built with the module's new requirements (age and terminal input, for `ci-box computer`); nothing in what it does changes.

## 0.6.0

Also reads `settings.<identity>.env` from the Factory's secrets folder, after `secrets.<identity>.env` and winning over it; nothing needs to move; on Windows, a name in the checkout's `.env` and two spellings of a name in one file now match in any case.

## 0.5.4

`list --open` now leaves out Duplicate issues, as it does Done and Canceled. `status --with-steps` no longer moves a Duplicate sub-issue. `file-advisories` no longer counts a Duplicate issue as open.

## 0.5.3

A relative `SETTINGS_FILE` or `SECRETS_FILES` path written in a checkout's `.env` is now read from that checkout's folder, not from the folder the command runs in. Absolute paths and paths set in the environment are as before.

## 0.5.2

No change in what it does: it imports packages that gained the Factory host file's place and reader (`machinedir.HostFiles`, `agentconf.ReadHost`).

## 0.5.1

The shared identity check moved into the secrets package; no change in behaviour.

## 0.5.0

The default folders are the Factory's own, under one machine folder (`efiongs-fomo` in the local app data folder on Windows, in the user config folder elsewhere); an older folder is used while it exists and the new one does not. Downloaded programs start afresh in the Factory's cache folder. `AFT_CACHE` and every path setting still win.

Settings and secrets lookup: the Factory's base secrets folder is read first, then the project's files (one lookup, `secretfile.Resolve`); an empty value is unset.

## 0.4.0

`linear file-advisories FILE --team T` files a dependency check's advisories (a JSON list of `{id, package, tool, detail}`): an advisory an open issue of the team names in its title, description or first 50 comments is skipped; the rest go, per tool, as a comment on the open issue titled `Deal with <language> dependency advisories` (its date ignored), else into a new Backlog issue of that title and the day's date. `--label` gives a new issue its label and `--language TOOL=LANGUAGE` names a tool's language (`govulncheck=Go` is built in). Nothing is written when nothing is new.

## 0.3.2

Built with the dependency set that now includes golang.org/x/tools (the program-start check); no change in what the tool does.

## 0.3.1

The suite's shared dependency list changed (the Monitor's window libraries were added), which gives every tool a new version number. What this tool does has not changed.

## 0.3.0

A Go program can ask whether a priority name is one of Linear's (`linear.ValidPriority`), so a project's settings are refused when it is loaded, not when an issue is filed. No command changes.

## 0.2.0

`move ISSUE TEAM` moves an issue and its sub-issues, at any depth, to another team and prints their new keys. Team labels the new team has by name are kept, the others are dropped and named; the status keeps its name where the new team has it, else takes the first of the same type in workflow order and says so. Everything is mapped before the first write, so a status with no match moves nothing; once something has moved, an error names what moved. Sub-issues of a third team stay there and are named.

## 0.1.1

Rebuilt only: the module's `go.mod` and `go.sum` gained `modernc.org/sqlite` for `model-use`, and both are part of every tool's source hash. Nothing changes in this tool.

## 0.1.0

New tool `linear`, the Linear client in Go, run as `.fomo-bin/fomo linear` once the pin names it. This first version reads: `team`, `check-setup`, `show`, `list` and `milestones`, with the same options, text and `--json` as the Python client it replaces. It finds its login as that client does (environment, the files SECRETS_FILES names, the file SETTINGS_FILE names, `.env` in the current folder) and shares its token cache. Output is UTF-8 on every system.

`list` gains opt-in options: `--open` (not Done or Canceled), `--all-pages`, `--full` (description, url, createdAt, status type, first 50 comment bodies) and a repeatable `--label` where every label must match. Without them it is unchanged: one page of at most 100.

`linear` gains the write commands, so it replaces the Python client: `create`, `status` (with `--with-steps`), `priority`, `slug`, `edit`, `assign`, `unassign`, `delegate`, `undelegate`, `comment`, `label-add`, `label-remove`, `label-create`, `attach`, `link`, `unlink`, `project`, `milestone`, `project-create`, `milestone-create`, `milestone-rename` and `relate`. Options, text output, `--json` data and exit codes are the Python client's; help is Go's own layout, and a wrong command line exits 2. `--description-file` and `--body-file` read UTF-8, drop a BOM and refuse a missing or empty file before anything is sent.
