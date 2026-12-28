MINOR
The Droplet's Start and Stop run from the box file's folder, with the launcher there, and need no listed project. They ignore any `FOMO_IDENTITY`, `SECRETS_FILES` and `SETTINGS_FILE` the Monitor inherited: the folder's `.env` names them. A pod's Drop is as before.
Where the box file's folder has no launcher, the window shows no Start or Stop, on Windows too, and `logs/monitor.log` says why once at startup. To have the buttons, run `fomo-agents install` in that folder.
The update keeps that folder's tools current: it places the Factory's package there when its `factory.toml` has an `[agents]` table, and writes the dev pod settings from there, no longer from a listed project. Where the folder has no launcher it does neither and says so in its own log.
