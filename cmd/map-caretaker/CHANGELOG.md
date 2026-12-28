# map-caretaker changelog

## 0.4.6

No change in what it does: the shared GitHub package gained a read of workflow runs for `plan runs`.

## 0.4.5

The placing code it shares lets OpenCode's read-only agents run `map-check lookup` by `.fomo-bin/fomo.exe` too.

## 0.4.4

Rebuilt with the Linear client whose open filter leaves out Duplicate issues. Nothing else changes in this tool.

## 0.4.3

A relative `SETTINGS_FILE` or `SECRETS_FILES` path written in a checkout's `.env` is now read from that checkout's folder, not from the folder the command runs in. Absolute paths and paths set in the environment are as before.

## 0.4.2

Rebuilt: a package it imports changed (OpenCode's read-only agents may run `.fomo-bin/fomo map-check lookup` in place of the package's `tools.py`).

## 0.4.1

* Reads a box file or pool file that has repository tables (`[[pods.repository]]`, `[[repository]]`). An older release refuses such a file.

## 0.4.0

`map-caretaker run` reads the branch audited and the settings file from the project's copy alone.

Removed: `--target` and `--settings` from `run` (the other commands keep `--settings`). Give `--project DIR`.

## 0.3.0

`map-caretaker run --project DIR` takes the branch audited and the settings file from the `factory.toml` of a copy of the repository, in place of `--target` and `--settings`, for a box that cannot know them when its job is written. With it the job runs nothing of the project's on the box: the first pass is given `word_limit_command` to run on its pod, the job's clone checks a tracked symlink out as a plain file, and its review session reads no `.env` of the project's clone. Without `--project` nothing changes.

## 0.2.3

Rebuilt with the shared landing code, which no longer reads soak runs; no change in behaviour.

## 0.2.2

Rebuilt with the Factory's updated model list and pinned tool versions (Claude Code 2.1.358, OpenCode 2.6.7); no change in behaviour.

## 0.2.1

A `[landing]` table that still has `release_tags` is refused by name, like any unknown key.

## 0.2.0

No change in what it does: it imports packages that gained the Factory host file's place and reader (`machinedir.HostFiles`, `agentconf.ReadHost`). `map-caretaker run` takes an optional `--release-from DIR` (the daemon's release checkout, which the box's job command gives): its noted Factory release is handed to the review pod as `--host-package`, so the scheduled audit's pod takes the daemon's release.

## 0.1.2

The shared identity check moved into the secrets package; no change in behaviour.

## 0.1.1

No change in what it does. It is built with the review packages, which no longer know PI (a review file needs `harness = "opencode"`).

## 0.1.0

New tool `map-caretaker`: the daily map pass, renamed from `map-audit` to say that it prunes and corrects cards, not only checks them. The commands, the job's settings and what it does to a card are as `map-audit` had them; the names are the new ones: the job's keys are `MAP_CARETAKER_APP_KEY` and `MAP_CARETAKER_CLIENT_ID`, its result file is `map-caretaker-result.json`, its pull request is titled "Map caretaker: <card>". `map-audit` is no longer released.

`map-caretaker run` takes an optional third argument, the number of a dropped caretaker pull request (digits only; anything else is refused): the first pass then starts from that pull request's first commit (the card's diff, a split's new cards and the index line) and its findings, kept only where they still hold at the new master. The clone, the settings, the caps and every judgement stay at the new master; a pull request that cannot be read or fetched, or is not the caretaker's for the card, gives a pass from scratch with the reason in the job's output.

The pull request's branch is `<branch_prefix><UTC date and time>` (`YYYY-MM-DD-HHMMSS`), so a rerun the same day never pushes to the branch of the pull request it replaces, whose deletion is best effort.

A dropped pull request whose head is an update merge is fetched deeper until the first commit's parent is present (at most three fetches), so its primer is no longer lost when the parent sits beyond the shallow boundary.
