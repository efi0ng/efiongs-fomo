# efiongs-fomo

Efiong's Factory Operating Model: an opinionated way to build software with AI agents, and the tools that hold it in place. MIT licensed.

This is one person's working setup, published to learn from. The workflow can be installed as a package: [docs/joining.md](docs/joining.md).

## The model

A person agrees a plan with an agent. Agents then build it, test it and submit it as a pull request, and the person approves. The model fixes how that work flows, so that the tools can stay simple:

* Plans, their steps and their status live in an issue tracker (Linear), not in the repository.
* Each plan has its own branch and its own worktree.
* Every change lands through a pull request, and its tests report as checks on that pull request.
* Long work (tests, reviews, whole agent sessions) runs on rented machines, called pods, leased for the job and dropped after it.
* A project describes itself in its own files: its team, its settings, its commands for checks and tests. The tools name no project.

A project that uses the model adopts these. What differs between projects is a setting or a command, never a different way of working.

## What is here

### The tools

The Go tools. Each is one program in `tools/cmd/<tool>/`, built for Windows, Linux and macOS, and reads its names and limits from a config file the project gives it.

| Tool | What it does |
| --- | --- |
| `map-check` | Checks a project's system map (`docs/map/`), and at submit that a change to a mapped file comes with its card. |
| `pod-pool` | Leases rented pods, one holder at a time, over NATS. |
| `dev-pod` | Brings up, lists and drops a pod for one agent session. |
| `review` | Runs a code review of a branch on a leased pod and keeps its record. |
| `job-runner` | Runs a project's long jobs as child processes and keeps their state. |
| `needs-you` | Keeps one list of what waits on the owner, and takes the owner's answers back to the agents. |
| `cistore` | The one program that talks to a project's CI bucket. |
| `pod-check` | Measures how busy a rented machine's host is. |
| `soak-check` | Refuses a branch whose counted files changed, unless a record shows they were tested as they are. |

### The workflow package

`workflow/` is the package `efiongs-fomo`: ten skills (`workflow/skills/efiongs-fomo-*`), eight agents (`workflow/agents/`) with one adapter per harness for Claude Code, OpenCode and PI (`workflow/adapters/`), the Linear and pages clients inside their skills, a sample `AGENTS.md` and `factory.toml` (`workflow/templates/`) and the Python tests of all of it (`workflow/tests/`). A project installs it with [Skillshare](https://github.com/runkids/skillshare) at a tag `workflow/vX.Y.Z`; what the project and the machine each supply is in [docs/joining.md](docs/joining.md). The service that tests and lands pull requests is still to come.

## Releases

Each [release](https://github.com/efi0ng/efiongs-fomo/releases) is tagged `v0.YYYYMMDD.N` and carries, for every tool, `<tool>-windows-amd64.exe`, `<tool>-linux-amd64` and `<tool>-darwin-arm64`, plus `manifest.json`: the suite version, each tool's own version, the hash of its source (`tools/internal/sourcehash`) and each binary's file name and sha256. `<tool> --version` prints both versions, e.g. `map-check v1.0.0 (efiongs-fomo v0.20261128.0)`. How a release is made: CONTRIBUTING.md.

The workflow package is released as the tag `workflow/vX.Y.Z` only: no GitHub Release (it would become the `latest` the tools' launcher pins), so the Releases page lists tool releases alone.

## Commit checks

Every commit here is checked by two Git hooks in `.githooks/`, written in POSIX `sh` (Git for Windows and Linux both run them). A commit is refused when:

* [gitleaks](https://github.com/gitleaks/gitleaks) (8.30.1) finds a secret in the staged changes;
* a staged file's name or content, the commit message, or the author or committer identity contains a term from a denylist;
* the author or committer email is not a `users.noreply.github.com` address;
* the denylist file is missing or empty.

The denylist is a plain text file kept outside this repository: one term per line, matched case-insensitively as plain text, `#` starts a comment. Its path is never committed. Turn the hooks on in each checkout, before the first commit:

```
git config core.hooksPath .githooks
git config aft.denylist /path/to/denylist.txt
```

(`AFT_DENYLIST` in the environment works instead of `aft.denylist`.) `gitleaks` must be on `PATH`.

Do not bypass the hooks with `--no-verify`.

## Tests

`sh tools/test/hooks_test.sh` makes a throwaway repository, turns the hooks on with a made-up denylist, and tries five commits: four that must be refused and one clean one that must pass. `sh tools/test/denylist_scan_test.sh` checks the workflows' denylist scan (`.github/scripts/denylist-scan.sh`) with a made-up term.
