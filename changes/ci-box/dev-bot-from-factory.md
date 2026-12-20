MINOR
The settings file's `[daemon] dev_bot` and `dev_email` are optional: left out, `ci-box` takes the login from the project's factory.toml (`dev_bot`) and builds the email as `<dev_bot_id>+<dev_bot>@users.noreply.github.com`. A value in the settings file still wins.
