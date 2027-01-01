# go-starts changelog

## 0.1.1

- Built with the module's new requirements (age and terminal input, for `ci-box computer`); nothing in what it does changes.

## 0.1.0

New tool `go-starts`: `go-starts check --root DIR --starter IMPORT_PATH [--allow FILE:FORM ...] [--json]` refuses Go code that starts a program other than through the starter package (`os/exec`, `os.StartProcess`, `syscall` and `x/sys` starts, `SysProcAttr` and `CreationFlags` assignments, `DETACHED_PROCESS`, `CREATE_NEW_CONSOLE`), so no start opens a console window on Windows. It loads the module at `DIR` for Windows, Linux and Mac and ignores test files. Exit 0 clean, 1 findings, 2 could not run (a package that does not load or type-check, no Go package under the root, a malformed `--allow`, a missing flag). `--json` prints the findings as one list of `file`, `line`, `code` and `message`; `file` is relative to the root with forward slashes. The Go it was built with must be at least the module's.
