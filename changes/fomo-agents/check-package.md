MINOR

`fomo-agents check-package [DIR]` checks a package folder against the format `fomo-agents` reads and writes nothing: the agent and skill headers (the YAML subset they use, `name` and `description`), `package.json` (every skill but the PM, `./agents`, the extension, all existing), the agent keys (the shared set, `name` the file's name, `mode: subagent`, `inheritSkills: true`, no bash rule) and the bundled-file paths (they resolve; an agent names no skill folder). It prints one `error:` line for each problem and exits 1 on any. These are the rules the package's own Python tests held.
