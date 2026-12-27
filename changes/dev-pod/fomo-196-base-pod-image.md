MINOR

* The pin file also holds Go, cistore and needs-you, marked `image`: only the pod image (`images/pod`) installs them. An account's set-up installs the same tools as before.
* `up` names the first clone's repository to the pool and warns when the pod has the pool's default image.
* `up --harness claude` now refuses a pod without Claude Code at the set-up stage and removes it: run `install-claude-code` in the project's set-up or image, or give `--latest` where the project's update installs it.
