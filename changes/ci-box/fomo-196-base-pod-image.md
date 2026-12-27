MINOR

* The box file may give a repository its own pod images in `[[pods.repository]]` tables (see `box.example.toml`), which a refresh writes to the central Droplet's pool file. A release from before this one refuses such a box file: update this computer's `ci-box` and the box before the file holds a table.
* A malformed image reference in `pods.image`, `pods.dev_image` or a repository table is refused.
