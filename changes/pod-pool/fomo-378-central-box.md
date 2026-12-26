MINOR
`pod-pool broker-config` takes `--product-box NAME`, repeatable: each named box gets a broker account of its own, with logins for its job service (`jobs.json`, which may also publish its jobs' stage words and ends), its self-update (`jobcaller.json`, `jobs.<box>.list` only), its pool calls (`agent.json`) and its log-store tokens (`driver.json`), written in `<out>/products/<NAME>/`. `jobcaller.json` of the central Droplet also reaches each box's job service and hears its stages and ends. Without the flag the config is unchanged.

A landing request may set `cpu`: the pool rents a new CPU pod for it, from a provider that rents CPU pods, in the landing's place and removed as any landing pod. With no `[cpu]` table, or when the request leaves out every provider that rents CPU pods, it rents a card pod instead and the grant's `cpu` is false. An earlier release refused such a request.

A CPU pod that is out of stock is refused as "no allowed CPU flavour is on offer", no longer as a card.
