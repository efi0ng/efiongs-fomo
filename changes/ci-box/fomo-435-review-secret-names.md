MINOR

A central Droplet's box file chooses the model key of the desk's reviews.

* `[review]` takes an optional `model_key_secret`, the name of the shared model key, and a `[[review.repo]]` an optional one of its own in its place. Either name must be in `secrets.box`, or the box file is refused by name.
* The set-up writes each `[[reviews.repo]]` of the daemon file with the repository's own name, else the shared one, else none. Without a name a repository's desk reviews have no paid fallback.
* Order: the release on the Droplet, and `ci-box` and the Monitor on this computer, first; then the box file's line, `ci-box box push` and a set-up. An older release refuses the new keys as unknown.
