# Agent rules for Pebble (a made-up sample project: replace each line with your own)

Pebble is a small note-taking app. The Factory's skills (`efiongs-fomo-*`) run its plans; this file supplies what they
ask the project for.

## Linear

* Team `SMP`; no project label (a team shared with other projects names its label here and every `list` and `create` passes it).
* Statuses: Backlog, Todo, Refined, In Progress, In Review, Done, Canceled. Labels: `refining`, `needs owner`, `escaped`.
  `python <efiongs-fomo-linear folder>/scripts/linear.py check-setup --team SMP` checks them.
* The client's login: `LINEAR_API_KEY` in `.env` at the checkout root (never printed, never committed). Agents act as `agent-pebble`;
  the owner is `owner`.

## Branches and worktrees

* One branch per plan, `wip/<plan>` (slug `smp-<n>-<words>`), in its own worktree `../pebble-worktrees/<plan>`.
  Never switch branches in the main folder.
* Commit identity: `pebble-agent <pebble-agent@users.noreply.example.com>`. Trailers: `Part of SMP-<step>`; a step's last
  commit ends `Completes SMP-<step>`; a plan is never named with a closing word.
* The progress log is `.agent-memories/working/<slug>-progress.md` on the plan's branch; the closing commit deletes it.

## Verification

* Interpreter: `python3`. Tests: `python3 -m pytest -q tests/` (about a minute); a step runs the tests of what it changed.
* Static checks: `make lint`, once at submit, never in a step.
* The system map is `docs/map/`; its check is `python <efiongs-fomo-map folder>/scripts/tools.py run map-check check`.
* Test levels: ordinary (in-process) and `slow` (marker; left out of the plain run).
* Disposable test data: a fresh folder under `pebble` in the system temp folder, deleted after the run.

## Landing

* Submit with `make submit PLAN=<plan>`: it opens a pull request and turns on auto-merge. The owner's approval and a green
  `check` merge it. After landing, `git pull --ff-only` in the main checkout, then remove the worktree and branch.
* Releases are made by the release job from change files in `changes/`; a session never writes or tags one.
