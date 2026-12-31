MINOR

- `ci-box computer set-up` makes a computer's own keys for the broker and for ssh to pods, prints the line that lists it, and writes its `pod-pool.toml`, `cistore.toml` and dev-pod machine file for the running server. `ci-box computer add` puts it in `computers.toml` beside the box file.
- `ci-box box push` sends a changed list to the running central Droplet, which takes the keys and restarts its broker. It is refused while a test, review or landing runs, when this checkout is behind GitHub, or when the server's release is too old.
- `ci-box start` gives a new central Droplet every listed key.
