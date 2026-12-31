MINOR

* A `[[pods.repository]]` of the box file may set `cpu_ram_gb`, the least memory of its CPU pods, together with `cpu_flavours`, the flavours that give it (see `box.example.toml`); they need `cpu_max_price_per_hour`. Without them nothing changes. A release from before this one refuses a box file or a pool file that holds them: update `ci-box` (on this computer and the box), `monitor`, `pod-pool` and `landing` before the keys are set. To go back: remove the keys, and remove the sized pods before an older `pod-pool` starts, since it does not know a saved pod's size.
