MINOR
New tool `monitor`, the Factory's Monitor, for every product line from one settings file. This release has the settings and `monitor check`; the window comes later.

The settings file is `monitor.toml` in `efiongs-fomo/monitor` of the user's settings folder (`--settings FILE` names another). It lists the projects (`name`, `repository`, `checkout`, `landing`) and, all optional, `login_folder`, `secrets_files`, `broker_login_folder`, `droplet` and `[daily_limits]` (`spend_usd`, `model_usd`). An unknown key is refused by name; `~` and `%NAME%` are expanded and every path must be absolute.

`monitor check` prints each project and what would be read for it: the branch it lands on, the bots, the review marker and the beginnings of its pods' names, all read from the project's own `factory.toml`, box settings and pool file, so nothing is written twice. It names every mistake (a project listed twice, a missing checkout, two projects whose pod names begin one another, a secrets file with a line that is not KEY=VALUE), writes nothing and prints no secret's value. Exit 0 no mistake, 1 a mistake, 2 a wrong command line. A project with no landing, or no pods, is valid.

`monitor --version` prints the tool's version and the suite's. Runs on Windows, Mac and Linux with no Python.
