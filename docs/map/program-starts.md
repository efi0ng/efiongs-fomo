---
paths:
  - command
  - internal/gostarts
  - cmd/go-starts
---
# Program starts

## What it is
How the Factory's Go code starts programs without a console window on Windows, and the check that refuses any other start.

* `command` (`command.New`, `command.Context`): the one starter. It returns an `*exec.Cmd` with `SysProcAttr` set (never nil). On Windows it adds `CREATE_NO_WINDOW` when the starting program has no console attached at all (`GetConsoleProcessList` returns 0: the Monitor, a detached watch, a launcher started by a GUI git client); with a console, even one with no window (a CI runner's `CREATE_NO_WINDOW` console), the child shares it. Elsewhere it sets nothing.
* A caller that needs more flags (a process group, breakaway, `Setsid`) adds them to the starter's with `|=`.
* `internal/gostarts`: the rule, type-aware. It loads a module for Windows, Linux and Mac and refuses every program start and flag assignment that bypasses the starter. `internal/gostyle` runs it for the repository and `browsertest/`, so `check` and `plan submit` refuse a bad start; its reasoned exemptions are in `internal/gostyle/main.go`.
* `cmd/go-starts check --root DIR --starter IMPORT [--allow FILE:FORM ...] [--json]`: the same rule as a released tool, for another project's Go module. Exit 0 clean, 1 findings, 2 could not run. Flags and output: `cmd/go-starts/README.md`.

## Runs on
Windows, Mac and Linux. The starter's Windows test runs in the `platform` job ([quality profile](quality-profile.md)); the rule runs wherever `gostyle` does.

## Used by
Every tool that starts a program, including the [Monitor](monitor.md), [job-runner](job-runner.md), [cistore](cistore.md) and the [launcher](fomo.md). Another project runs `go-starts` against its own starter.

## Touches
`golang.org/x/tools/go/packages` (loads and type-checks the packages), [quality profile](quality-profile.md) (`gostyle`, the `platform` list), [release](release.md) (a change to `command` changes every tool's source hash).

## Gotchas
* A new exemption is the owner's to agree, like any loosened check ([quality profile](quality-profile.md)); the current ones are named with their reasons beside the rule's call in `internal/gostyle/main.go`.
* The rule does not see flags built at run time, third-party modules, scripts (PowerShell run from Go), a slice of `exec.Cmd` or the Mac window files built with cgo; the starter's own Windows test is the proof for the starts it covers.
* A package that fails to load or type-check stops the rule (exit 2); it is never a pass. A module with no non-test package, such as `browsertest/`, has nothing to refuse.
* `go-starts` refuses a module on a newer Go than the one it was built with, so a project moves to a newer Go only after the Factory's next release.

## Avoid
* Hiding the window when the starting program has a console, windowed or not: a child of a terminal keeps its output, input and Ctrl-C, and a child given a new console of its own (what `CREATE_NO_WINDOW` does) no longer receives the Ctrl-Break sent to its parent's console (the launcher's Ctrl-Break tests hung on `windows-latest`). `GetConsoleWindow` cannot tell a windowless console from none.
* `DETACHED_PROCESS` and `CREATE_NEW_CONSOLE` in `CreationFlags`: the rule refuses both (the second makes Windows ignore `CREATE_NO_WINDOW`).

## Removed
* The per-package hiding helpers (`internal/monitor/podfeed/hide_*.go`, and the copies in `commands`, `needsyou/local`, `jobs` and `cistore`, the last with `DETACHED_PROCESS`): the starter replaced them; those packages keep only the extra flags they add.

## Quality
* **What matters most:** compatibility first (a program started from a window program opens no console, and one started from a terminal behaves as before), then reliability (a start the rule cannot load stops the check), maintainability, performance.
* **Evidence a change needs:** the starter's Windows test in the `platform` job, which fails on a start that gets a window, and the rule's own tests.
* **Only the owner checks:** that the released Monitor opens no console window on the owner's machine; a new exemption.
