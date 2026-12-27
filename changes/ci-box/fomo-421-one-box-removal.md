MINOR
`ci-box` works only on the boxes of a box file and no longer reads a project's `[ci_box]` settings file.

Removed: `--config` from every command, `--target` from `start` and `set-up`, and the one-box Droplet (its set-up, daemon file, `status` and `stop` lines). A command that needs a box now stops before any call unless it is given `--box` or this computer's `ci-box.toml` names one as `box_file`. A Droplet built from a settings file cannot be stopped with this release: stop it in DigitalOcean's console and remove its pods at their providers.
