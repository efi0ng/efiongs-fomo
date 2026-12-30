MINOR

A daemon file's `[[reviews.repo]]` takes an optional `model_key_secret`: the name of the secret that holds that repository's model key. Without it the repository's desk reviews have no paid fallback. An empty value is refused by name. Install this release before a daemon file names the key: an older one refuses it as unknown.

An empty `model_key_secret` is refused in any spelling of its case (`Model_Key_Secret`).
