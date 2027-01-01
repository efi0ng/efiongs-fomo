MINOR

- Clients, pods and product boxes find the server by its full tailnet name, so a start after a stop needs no file changed. A start is refused while a stale machine holds that name.
- A start brings no broker login and no pool key to the computer that runs it, and is refused when `computers.toml` does not list that computer. `stop` signs in with the computer's own key.
- A start names each part it will leave off; `start --check` says the same and changes nothing.
- `[droplet] broker_keys = true` in the box file gives each service and product box a key in place of a password.
- `computer add` and `status` no longer report a replaced key or a difference where there is none.
