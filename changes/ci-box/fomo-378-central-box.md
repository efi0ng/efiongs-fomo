MINOR
`ci-box` can set up and check a central Droplet, one that runs only the Factory's code, from a box file alone: a TOML file kept in a private repository that holds what that Droplet differs in (its names and size, the GitHub App, the products and their boxes, the review desk's repositories, and the names of the keys and settings to send). `cmd/ci-box/box.example.toml` is an example.

* Name the box file in `<user config folder>/efiongs-fomo/ci-box.toml` as `box_file = "/path/to/it"`, or give `--box FILE`. With neither, `ci-box` reads a product's settings as before, and `--config` still does, whatever that file names.
* `start` puts the box file on the Droplet, readable by root only, and `ci-box box push` sends a changed one.
