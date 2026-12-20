PATCH
`[landing] deploy_key` and `deploy_key_proof` are taken when absolute on the host that lands or on the machine reading them, so `landing watch` on Windows works for a project that lands on Linux (`/srv/...` paths). A relative path is still refused on every platform.
