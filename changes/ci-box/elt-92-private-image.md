MINOR

A `[[pods.repository]]` of the box file may set `registry_id`, the provider's registry credential for a private `image` (see `box.example.toml`). Without it nothing changes. A release from before this one refuses a box file or a pool file that holds the key: update `ci-box` (on this computer and the box), `monitor`, `pod-pool` and `landing` before it is set. To go back: remove the key, name an image that can be pulled without a login, and send the files again with the newer release before the older one starts.
