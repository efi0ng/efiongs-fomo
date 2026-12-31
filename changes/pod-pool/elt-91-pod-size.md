MINOR

* A `[[repository]]` of the pool file may set `cpu_ram_gb` with `cpu_flavours`: its CPU pods are rented from those flavours with at least that memory, and a pod rented with another number is not granted to it. A size no allowed flavour gives is answered by the repository's name and the GB. Older releases refuse a pool file with these keys: update before they are set. To go back: remove the keys, and remove the sized pods before the older `pod-pool` starts.
