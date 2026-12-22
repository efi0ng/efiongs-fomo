MINOR
The default folders are the Factory's own, under one machine folder (`efiongs-fomo` in the local app data folder on Windows, in the user config folder elsewhere); an older folder is used while it exists and the new one does not. Downloaded programs start afresh in the Factory's cache folder. `AFT_CACHE` and every path setting still win.

`settings` also writes Read and Edit deny rules for the base's `secrets`, `logins`, `ci`, `backup`, `keys` and `state` folders into Claude Code's (`permissions.deny`) and OpenCode's (`permission.read`, `permission.edit`) user settings, in the running system's path form. It adds its own entries and keeps every other key and the person's own rules; a second run changes nothing. Run `settings` again on a pod or target account to get them.

With no cache folder (no home folder) it stops and says to give `--cache DIR`.

OpenCode's settings file is under `XDG_CONFIG_HOME` when this account sets it. A file that already has the current `permissions` list gets the Factory's rules appended to that list (not the superseded `permission` map). The person's `permission.read` and `permission.edit` rules keep their order and the Factory's come last, so they win.
