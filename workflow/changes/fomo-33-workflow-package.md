MINOR
The Factory's workflow is now a package, `efiongs-fomo`, released from this repository as the tags `workflow/vX.Y.Z`.

* Ten skills (`workflow/skills/`), eight agents as harness-free bodies (`workflow/agents/`) with one adapter per harness for Claude Code, OpenCode and PI (`workflow/adapters/`), installed with Skillshare: `docs/joining.md`.
* The Linear client and the pages client travel inside their skills; the map skill pins the tools release.
* The Linear client has `check-setup --team KEY [--label LABEL]`: read only, it checks that the login works and that the team has the statuses and labels the workflow needs, printing names only.
* `workflow/templates/` holds a sample `AGENTS.md` and `factory.toml`.
* A package release is a tag only: no GitHub Release, so the tools' `latest` Release stays the launcher's `pin latest`.
