MINOR
`secrets push` (live box and trial) now also makes the pool's keys file what a start writes, from the pool settings' `key_env` names, and restarts the pool (`systemctl try-restart`, 120 s) only when the file differs or is missing and the pool is running (a stopped pool is said and takes the keys when it starts); a trial's file holds only its own keys. Its lines name keys, never values; a failed write or restart exits 1 and says the pool still runs on the old keys (a failed restart also gives the restart command).

`dev-pod-settings`: a new optional pair `[dev_pod] app_key_from` (a name in `[dev_pod.files]`) and `app_key_setting` names the file and setting that hold the dev bot's App key file, so dev pods get that key and never the checkout's own (the landing bot's); when the pair is set and the file or setting cannot be read, the App key is left out. Without the pair, the checkout's own key file is named, as before.

`dev-pod-settings`: the private word list is the file the global git setting `aft.denylist` names, else the project's `[dev_pod.files] denylist`.
