# fomo-agents changelog

## 0.2.1

Claude Code read-only agents keep the Skill tool, so they can load their skills: the `tools` line is no longer added.
A default model or PI extension entry set by an earlier install is removed when the config or package no longer sets it, unless the user changed the model since (a note says so).
The package cache is keyed on the repository as well as the ref; the anonymous clone also clears any configured extra auth header.

## 0.2.0

`[agents]` takes `harnesses`, the harnesses the project supports. A harness outside the list is placed with the package defaults: its `[agents.<harness>]` choices are not applied, and `install` prints a note.

## 0.1.0

New tool. `fomo-agents install` places the Factory's workflow package (skills and agents) from a tagged release of the package repository into the work user's own Claude Code, OpenCode and PI folders, renders each agent with the models and tool limits the project's `factory.toml` `[agents]` table chooses, sets each harness's default model in the user's settings, and registers the PI deny-paths extension. `fomo-agents check` warns when a harness does not list a chosen model. It writes nothing in the project; a model a harness does not take is a warning, never a failure.
