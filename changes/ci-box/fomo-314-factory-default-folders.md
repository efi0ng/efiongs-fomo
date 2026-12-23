MINOR
The default folders are the Factory's own, under one machine folder (`efiongs-fomo` in the local app data folder on Windows, in the user config folder elsewhere); an older folder is used while it exists and the new one does not. Downloaded programs start afresh in the Factory's cache folder. `AFT_CACHE` and every path setting still win.

Settings and secrets lookup: the Factory's base secrets folder is read first, then the project's files (one lookup, `secretfile.Resolve`); an empty value is unset.

Box settings: `[pc] folder`, `[users] sudoers` and `[pc] deploy_key_file` are optional (the Factory's own names, `efiongs-fomo-ci`, `/etc/sudoers.d/efiongs-fomo-ci` and `.ssh/efiongs-fomo-ci-deploy`, when left out), and `[folders] credentials` names the box's credentials folder (default `<config>/<[pc] folder>`, so a settings file that names today's values sets up the same box). This computer's CI logins are in the base's `ci` folder; the older `<local folder>/<[pc] folder>` is used while it is there and `ci` is not. `[dev_pod] model` with no `claude_token_file` names `claude.json` (the file the Monitor writes) in the base's `logins` folder; a missing `claude_token_field` is the pod's default field.

An empty `[pc] folder`, `[users] sudoers` or `[pc] deploy_key_file` is refused; the default stands only for a key left out. Environment names match in any case on Windows.
