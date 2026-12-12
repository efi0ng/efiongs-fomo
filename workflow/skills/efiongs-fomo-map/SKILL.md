---
name: efiongs-fomo-map
description: "Use when a project keeps a system map (docs/map) and you must check it: after changing a card, before submitting a branch, or when the map steward closes a plan. Runs the map and submit-rule check; holds the card format."
---

# System map

A project's system map is `docs/map/README.md` (the index) and one card per part of the system
(`docs/map/<name>.md`). It says what already exists, where it runs and what was decided. The
card format is in `references/card-format.md`. When a card and the code disagree, the code is
right: fix the card in the same branch.

## The command

Run it from the project root, with the Python the project uses and the path to this skill's folder where the project installed it:

```
python <this skill's folder>/scripts/tools.py run map-check check
python <this skill's folder>/scripts/tools.py run map-check coupling --base <ref>
python <this skill's folder>/scripts/tools.py run map-check cards --json
python <this skill's folder>/scripts/tools.py run map-check lookup PATH...
python <this skill's folder>/scripts/tools.py run map-check queue [--count N] [--json]
```

* `check`: every card is in the index and every index link is a card; every card has its front
  matter, its six sections in order (with the optional sections `docs/map/map.toml` switches on, e.g.
  `sections = ["quality"]`; none by default; a section may not be empty, "None known" or "Not
  assessed" stands for nothing written), existing `paths` and links, and no merge conflict marker lines. `README.md` and `removed.md`
  in `docs/map` are not cards.
* `coupling --base <ref>`: the submit rule. A branch that changes a file under a card's `paths`
  must change that card, or name it in a commit message of the branch with a line
  `Card-checked: docs/map/<card>.md` (one card a line; it counts only for an existing card whose
  `paths` the branch touches). Changes to the installed copies of
  these skills and agents and to the map folder itself never ask for a card.
* `cards --json`: the cards as data (`name`, `text`, `paths`, `reviewed`, `has_front_matter`,
  `sections`). `reviewed` is `{commit, date}` or null. A project's own checks read cards from here
  instead of parsing them again.
* `queue`: the map audit's order: never-reviewed cards first (oldest card first), then the oldest
  reviews. An edit or a `Card-checked:` line never moves a card.
* `Card-reviewed: docs/map/<card>.md`: a line in a commit of the map audit, the only record that
  every claim on the card was checked against the code. Plans and the steward never write it.
  The audit's prompt is `references/audit-prompt.md`.
* `lookup PATH...`: one line per path, `<path>: <card>.md, <card>.md` (every card whose `paths`
  cover it, sorted), `<path>: no card`, or `<path>: excluded (map file|synced copy)` (the exclusions
  `coupling` uses). A directory matches the cards with paths inside it. It prints no card text. A
  path outside the root exits 2.
* `--version` prints the tool's version; `--root DIR` points any command at another project root.
* Exit 0: sound. 1: problems found (printed) or the change refused. 2: usage or I/O error.

## The launcher

`scripts/tools.py` (standard library Python) runs the tools of
[efiongs-fomo](https://github.com/efi0ng/efiongs-fomo) (public) at the release
the skill pins in `scripts/tools-manifest.json` (that release's `manifest.json`, verbatim). The
first run of a release downloads its binary for this platform (`windows-amd64`, `linux-amd64`,
`darwin-arm64`; the last untested on a Mac), checks its sha256 and keeps it in a per-user cache:
`%LOCALAPPDATA%\efiongs-fomo\<suite>\` on Windows, `~/.cache/efiongs-fomo/<suite>/`
elsewhere; the environment variable `AFT_CACHE` replaces the cache root. The tool's output and
exit code pass through. A platform the release has no binary for, a bad sha256 or a failed
download stops with a message and exit 2. Nothing is installed on PATH and there are no hooks.

* `tools.py --version` prints the pinned suite.
* `tools.py pin latest` (or `pin <tag>`) moves the pin: it rewrites `tools-manifest.json` from the
  release and prints each tool's old and new version, marking a MAJOR change. Moving the pin is
  a change in this repository, made by a session on command.

## A project's own checks

Rules that belong to one project (for example, every tool module, page, job or queue must be on
a card) stay in that project. Run them after the shared check, and read the cards from
`cards --json`. The project's `AGENTS.md` says which commands make up its map check.

## Changing the checker

The checker's source, tests and releases are in `efi0ng/efiongs-fomo` (`tools/cmd/map-check/`);
change it there, through that repository's pull requests and release. To use a new release, run
`tools.py pin latest` in a worktree of `efi0ng/efiongs-fomo` (never in an installed copy), run the
tests (`workflow/tests/map`) and open a pull request that changes
`workflow/skills/efiongs-fomo-map/scripts/tools-manifest.json` with a package change file. Each project
picks up the new pin when it installs the next package tag.

**A change to the card format** (a new or renamed section or front-matter field) **is the
owner's to approve.** It breaks every opted-in project's cards when it installs the next package.
