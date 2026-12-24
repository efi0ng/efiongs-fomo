MAJOR
`fomo-agents` stops running, placing and checking PI; it supports Claude Code and OpenCode.

* `run pi` and `model pi` are refused (exit 2), naming `claude` and `opencode`. `install` no longer writes `.fomo/pi/agents`, `check` no longer asks about `.pi/settings.json` or `.pi/...` project names, and the model check no longer runs `pi --list-models`. The placed layout is now 4, so the first `run` or `install` places `.fomo/` again, without the PI folder.
* A `[agents.pi]` table, or `pi` in `agents.harnesses`, in `factory.toml` is no longer read: `install`, `check`, `run` and `model` print one `warning:` line naming what to remove, and go on. Remove it from the file. If `pi` was the only entry in `agents.harnesses`, the list is now empty, and an empty list means all harnesses: the `[agents.claude]` and `[agents.opencode]` choices are then placed. Set `harnesses` to what the project runs.
* The package's list of skills and agents is read from the `fomo` key of its `package.json`, `{"skills": [...], "agents": [...]}`; where that key is absent the `pi` key of packages released so far is read, so they still install.
* `check-package` no longer asks for the PI extension or for `inheritSkills: true` in each agent (a file that carries it still passes), and accepts either manifest key.
* The project's own `.pi/` is never written or removed; delete any `.pi/settings.json` pointers the project tracked for `.fomo/` yourself.
