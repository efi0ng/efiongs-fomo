MINOR

Reads a pool file whose `[[repository]]` sets `registry_id`, so a private `image` can be rented for a landing. A release from before this one refuses a box file or a pool file that holds the key: update `ci-box` (on this computer and the box), `monitor`, `pod-pool` and `landing` before it is set. To go back: remove the key.
