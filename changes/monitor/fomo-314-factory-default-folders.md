MINOR
The default folders are the Factory's own, under one machine folder (`efiongs-fomo` in the local app data folder on Windows, in the user config folder elsewhere); an older folder is used while it exists and the new one does not. Downloaded programs start afresh in the Factory's cache folder. `AFT_CACHE` and every path setting still win.

Settings and secrets lookup: the Factory's base secrets folder is read first, then the project's files (one lookup, `secretfile.Resolve`); an empty value is unset.

The Monitor's `login_folder`, `secrets_files` and `broker_login_folder` default to the Factory's `logins` folder, its `secrets` settings files and its `ci` folder when the settings file leaves them out; a default folder that is not there is not an error, and `monitor check` marks each default path "(default)".

A key written empty (`login_folder`, `broker_login_folder`, `secrets_files = []`) stays empty: the defaults fill only keys the file leaves out. The default secrets files follow the shared rules (an empty value replaces nothing, an identity that is a path is refused).
