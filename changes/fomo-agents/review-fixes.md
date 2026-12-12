PATCH
Claude Code read-only agents keep the Skill tool, so they can load their skills: the `tools` line is no longer added.
A default model or PI extension entry set by an earlier install is removed when the config or package no longer sets it, unless the user changed the model since (a note says so).
The package cache is keyed on the repository as well as the ref; the anonymous clone also clears any configured extra auth header.
