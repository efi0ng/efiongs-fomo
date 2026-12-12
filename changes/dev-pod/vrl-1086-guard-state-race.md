PATCH
No change to the installed guard: its test no longer races the report and sync it starts in the background, which failed `go test` now and then on a busy machine. Nothing to reinstall.
