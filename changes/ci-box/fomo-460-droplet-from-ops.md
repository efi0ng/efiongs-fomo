MINOR
The box's folder is now the one its box file is in, whatever folder `ci-box` runs in: the pin there names the Factory's programs, the `.env` there this computer's files, and the log store's program runs there. No checkout gives them any more.

Before you update: run `fomo-agents install` in the box file's folder, and give that folder the `.env` your checkout had. With no pin there, `start` is refused before anything is created, and a `stop` that would sweep the pool's pods is refused before it touches the Droplet (`--force` destroys it and says the pods were not swept).

`status` takes the pages link host from `PAGES_BASE` in this computer's settings and reads no `efiongs-fomo-pages.toml`.
