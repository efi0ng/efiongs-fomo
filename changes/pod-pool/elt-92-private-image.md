MINOR

A `[[repository]]` of the pool file may set `registry_id`, the provider's registry credential for its `image`, so that image may be private. Its test, review and landing pods are then rented from RunPod only, and with no such provider the request is refused. A pod rented under another credential, or none, is not granted to it. Without the key nothing changes. A release from before this one refuses a box file or a pool file that holds the key: update `ci-box` (on this computer and the box), `monitor`, `pod-pool` and `landing` before it is set. To go back: remove the key.
