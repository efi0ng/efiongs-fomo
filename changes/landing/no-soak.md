MINOR
A pull request's total cost no longer counts soak runs, including a soak cost already posted on it.

`soak_marker` in `[daemon]` of `factory.toml` is no longer read. It may be removed once every copy of `landing` and `monitor` that reads the file has this release: an older one refuses the file without it.
