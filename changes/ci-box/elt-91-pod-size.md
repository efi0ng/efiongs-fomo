MINOR

* A `[[pods.repository]]` of the box file may set its CPU pods' memory and the flavours that give it, with `cpu_ram_gb` and `cpu_flavours` together (see `box.example.toml`); they need `cpu_max_price_per_hour`. Without them nothing changes. A release from before this one refuses a box file that holds them: update this computer's `ci-box` and the box first.
