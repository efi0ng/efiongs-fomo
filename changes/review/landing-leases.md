PATCH
The pool's answers may carry the new optional fields `card`, `running_since` and `provider` (landing leases); this tool sends no landing request and behaves as before. A pool request that finds no allowed card on offer now answers `no pod` naming no provider.
