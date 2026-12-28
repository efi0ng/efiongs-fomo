MINOR
The box's folder is now the one its box file is in, whatever folder `ci-box` runs in: the pin there names the Factory's programs, the `.env` there this computer's files, and the log store's program and the global git setting for the denylist (`aft.denylist`, a conditional include too) are read from there. No checkout gives them any more.

Before you update: run `fomo-agents install` in the box file's folder. Its `.env` needs only the identity line (`FOMO_IDENTITY=<name>`); values stay in the Factory's machine files. With no pin there, `start` is refused before anything is created, a product box's refresh included, and a `stop` that would sweep the pool's pods is refused before it touches the Droplet (`--force` destroys it and says the pods were not swept).

A relative `SETTINGS_FILE` or `SECRETS_FILES` path in a `.env` is now taken from that `.env`'s folder. `status` takes the pages link host from `PAGES_BASE` in this computer's settings and reads no `efiongs-fomo-pages.toml`.

A `stop --wait` that gives up, or that finds the pin gone after its wait, destroys nothing and takes back its request to the daemon to start no more landings.
