MINOR

The box file takes an account's entry as `[[dev_pod.targets]]`, which `dev-pod-settings` writes to the machine file; the extra file's entry of the same name may only add `secret_files`. It refuses a target `dev-pod` would refuse, naming the entry and key, and says when the extra file is missing. An older release refuses a box file with this table, so add it once every computer and box that reads the file runs this release.
