---
paths:
  - cmd/map-check
  - internal/cardtext
---
# map-check

## What it is
The checker for a project's system map (`docs/map/`) and for the commit-message rules that keep cards honest. One program, `cmd/map-check`; every command takes `--root DIR`.

* `check`: the map's problems (index, front matter, sections, paths, links, conflict markers, empty sections), then the count; exit 1 when there are any (`checks.go`, `cards.go`).
* `coupling --base REF`: the cards whose paths hold a file changed in `REF...HEAD` that the branch did not edit or name in a `Card-checked:` line; exit 1 when there are any (`coupling.go`).
* `lookup PATH...`: the cards that cover each path, "no card", or why coupling never asks for it (`lookup.go`).
* `cards --json [--ref REF]`: every card with its text, paths, sections, invariants (the sub-bullets under `* **Invariants:**` in Quality, wrapped lines joined) and newest `Card-reviewed` commit; `--ref` reads the cards as they are at a git ref. `internal/cardtext` reads the cards and parses the invariants, shared with [plan](plan.md). `queue [--count N] [--json]`: the cards in audit order, never-reviewed first (`history.go`).
* `message --rules FILE (--file MSG | --commits REV... --branch B)`: judges a commit message (the commit-msg hook) or the commits about to be pushed against six rules (`message_rules.go`): card lines name one existing card, a `Card-checked:` commit changes only the allowed paths, the issue line, no closing word on a plan, no `Co-Authored-By`, `Card-reviewed:` only on an audit branch.
* `docs/map/map.toml`: `sections = ["avoid", "quality"]` switches the optional sections on (`config.go`); no file means none.

## Runs on
Any machine with `git` on the path; it shells out to `git diff` and `git log`.

## Used by
A project's submit (`check`, `coupling`), its commit hooks (`message`) and its map audit (`queue`, `cards --json`).

## Touches
The project's `docs/map/` and, for `message`, its TOML rules file. Git history: `Card-checked:` and `Card-reviewed:` lines.

## Gotchas
* Coupling matches by path prefix: a card path `src` covers every file under it.
* Changes under `docs/map/` never ask for a card (they mark the card of that name as edited); neither do `.opencode/` and `.skillshare/`.
* Coupling and `lookup` use no rename detection: a file moved out of a card's path counts as changed there.
* A `Card-checked:` or `Card-reviewed:` value counts only as one word. Coupling skips a longer line as wrapped prose; `message` refuses it.
* `message` has no built-in project values: the rules file must give every key (`commitrules.go`), and an unknown or missing key is exit 2, never a looser rule.
* A probe of `coupling` on a branch that adds the cards passes vacuously: changes under `docs/map/` count as edits. Probe by changing a covered file in a throwaway commit, then drop it.
* Exit codes: 0 clean, 1 problems found, 2 usage or an unreadable map, rules file or history.

## Avoid
* A card path of `changes/` or of a folder that takes in most of the repository: every pull request would ask for that card.
* A project's names (branch pattern, issue key, closing words) built into the tool: they come from the rules file.

## Removed
None known.

## Quality
Not assessed.
