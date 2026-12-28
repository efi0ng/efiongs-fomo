# efiongs-fomo

Efiong's Factory Operating Model: an opinionated way to build software with AI agents, and the tools that hold it in place. MIT licensed.

This is one person's working setup, published to learn from. It is not yet packaged for anyone else to install.

## The model

A person agrees a plan with an agent. Agents then build it, test it and submit it as a pull request, and the person approves. The model fixes how that work flows, so that the tools can stay simple:

* Plans, their steps and their status live in an issue tracker (Linear), not in the repository.
* Each plan has its own branch and its own worktree.
* Every change lands through a pull request, and its tests report as checks on that pull request.
* Long work (tests, reviews, whole agent sessions) runs on rented machines, called pods, leased for the job and dropped after it.
* A project describes itself in its own files: its team, its settings, its commands for checks and tests. The tools name no project.

A project that uses the model adopts these. What differs between projects is a setting or a command, never a different way of working.

## What is here today

The Go tools. Each is one program in `cmd/<tool>/`, built for Windows, Linux and macOS, and reads its names and limits from a config file the project gives it.

| Tool | What it does |
| --- | --- |
| `map-check` | Checks a project's system map (`docs/map/`), and at submit that a change to a mapped file comes with its card. |
| `pod-pool` | Leases rented pods, one holder at a time, over NATS. |
| `landing` | Tests a pull request before it merges, or the whole suite of a branch, on a pod it leases, and reports a result document. |
| `dev-pod` | Brings up, lists and drops a pod for one agent session. |
| `review` | Runs a code review of a branch on a leased pod and keeps its record. |
| `job-runner` | Runs a project's long jobs as child processes and keeps their state. |
| `needs-you` | Keeps one list of what waits on the owner, and takes the owner's answers back to the agents. |
| `cistore` | The one program that talks to a project's CI bucket. |
| `pod-check` | Measures how busy a rented machine's host is. |
| `fomo-agents` | Places the workflow package's skills and agents for Claude Code and OpenCode, with the models a project chooses, and starts a session with them (`run`); `check-package` checks a package folder against the format it reads. |
| `linear` | The Linear client: reads and changes issues, projects and milestones through Linear's API, with the same commands, text and `--json` as the Python client it replaces. |
| `pages` | Publishes an agent page (HTML or Markdown) to a project's pages repository and prints its link, with `list` and `remove`. |
| `release` | Makes a release and checks that a pull request asks for one: the suite's per-tool versions and dated tags, and the workflow package's single version, by a `release.toml` each repository commits. |
| `quality` | The quality figures of a project's landings (what a branch changed, how long its pod took, why a red run was red), from the `[quality]` table of its `factory.toml`. |
| `pm-check` | The PM's check: sessions, the Needs you list, dev pods, default branches, pull requests and Linear lists in one read-only command. |
| `progress` | A plan's progress log in the project's bucket: `append` a note (scanned for secrets), `show` the notes, `link` a 24-hour link to them. |
| `go-starts` | Refuses Go code that starts a program other than through one starter package, so no start opens a console window on Windows. |
| `hooks` | Places a clone's git hooks and runs them: the Factory's own part of each git event, then the steps the project's `factory.toml` names. See [cmd/hooks](cmd/hooks/README.md). |

## The workflow package

The skills and agent definitions that drive the workflow live in [efiongs-fomo-agents](https://github.com/efi0ng/efiongs-fomo-agents). `fomo-agents` places them for a project; this repository holds only the tools.

## Layout

| Entry | What it holds |
| --- | --- |
| `cmd/` | One folder per tool: its `main` package, `README.md`, `CHANGELOG.md` and `version.go`. |
| `internal/` | The packages the tools share. |
| `changes/` | Change files waiting for the next release (CONTRIBUTING.md). |
| `images/pod/` | The pod image: the base a product builds on, and the Factory's form of it (its README). |
| `.github/` | The workflows (`check`, `release`) and the scripts they run, with those scripts' tests. |
| `factory.toml`, `AGENTS.md` | This repository's own project settings and the rules for agents working on it. |
| `release.toml` | The rule `release` follows in this repository. |
| `go.mod`, `go.sum` | The Go module. |
| `LICENSE`, `CONTRIBUTING.md`, `.gitattributes`, `.gitignore` | The licence, how to contribute, line-ending rules, files Git leaves out. |

## Releases

Each [release](https://github.com/efi0ng/efiongs-fomo/releases) is tagged `v0.YYYYMMDD.N` and carries, for every tool, `<tool>-windows-amd64.exe`, `<tool>-linux-amd64` and `<tool>-darwin-arm64`, plus `manifest.json`: the suite version, each tool's own version, the hash of its source (`internal/sourcehash`) and each binary's file name and sha256. `<tool> --version` prints both versions, e.g. `map-check v1.0.0 (efiongs-fomo v0.20261128.0)`. How a release is made: CONTRIBUTING.md.

## Commit checks

Every commit and push here is checked by the Factory's git hooks ([cmd/hooks](cmd/hooks/README.md)), which `factory.toml` asks for. A commit or a push is refused when:

* [gitleaks](https://github.com/gitleaks/gitleaks) (8.30.1 or newer, on `PATH`) finds a secret;
* a file's name or content, a commit or tag message, or an author, committer or tagger identity contains a term from a denylist;
* an author, committer or tagger email is not a `users.noreply.github.com` address;
* the denylist file is missing or empty.

The denylist is a plain text file kept outside this repository: one term per line, matched case-insensitively as plain text, `#` starts a comment. Its path is never committed.

Turn the hooks on once in each clone, before the first commit; its worktrees share them. The hooks run the clone's launcher, so place that first: `fomo-agents install`, which a fresh clone gets by the first-download script ([A fresh machine](cmd/fomo-agents/README.md#a-fresh-machine)). Then:

```
git config aft.denylist /path/to/denylist.txt
.fomo-bin/fomo hooks on
```

The hooks need git 2.36 or newer. (`AFT_DENYLIST` in the environment works instead of `aft.denylist`.) A clone that still has `core.hooksPath` set runs `git config --unset core.hooksPath` first.

Do not bypass the hooks with `--no-verify`.

## Tests

`sh .github/scripts/denylist-scan-test.sh` checks the workflows' denylist scan (`.github/scripts/denylist-scan.sh`) with a made-up term. The Go tests run with `go test ./...`.
