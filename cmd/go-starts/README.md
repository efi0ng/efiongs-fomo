# go-starts

Refuses Go code that starts a program other than through one starter package. On Windows a program started by one with no console opens its own window; a starter that sets the hiding flags is the one place that must be right.

```
go-starts check --root DIR --starter IMPORT_PATH [--allow FILE:FORM ...] [--json]
go-starts --version
```

It loads the Go module at `DIR` for Windows, Linux and Mac (cgo off) and, ignoring test files and the starter's own package, refuses any reference to a program start (`os/exec`, `os`, `syscall`, `x/sys/unix`, `x/sys/windows`), an assignment to `exec.Cmd`'s `SysProcAttr` or to `CreationFlags`, and a `DETACHED_PROCESS` or `CREATE_NEW_CONSOLE` creation flag (each written however the constant is). `--allow` leaves one form out in one file (`FILE` relative to the root with forward slashes, `FORM` as a finding's code, e.g. `internal/x/start_unix.go:syscall.Exec`); it may be repeated.

Each finding prints as `file:line: code: message`; with `--json`, one list of `{"file", "line", "code", "message"}` (`[]` when clean).

Exit status: 0 clean, 1 findings, 2 it could not run (a package that does not load or type-check, no Go package under the root, a malformed `--allow`, a missing flag). The Go it was built with must be at least the module's.
