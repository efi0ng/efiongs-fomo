MINOR
The default folders are the Factory's own, under one machine folder (`efiongs-fomo` in the local app data folder on Windows, in the user config folder elsewhere); an older folder is used while it exists and the new one does not. Downloaded programs start afresh in the Factory's cache folder. `AFT_CACHE` and every path setting still win.

A target with no `key_file` and a machine file with no `ssh_key_file` logs in with `keys/<target>` in the Factory's machine folder; a target's own key, then the machine's, still come first.
