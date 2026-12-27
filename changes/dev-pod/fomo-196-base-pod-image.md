MINOR

* The pin file also holds Go, cistore and needs-you, marked `image`: only the pod image (`images/pod`) installs them. An account's set-up installs the same tools as before.
* `up` names the first clone's repository to the pool and warns when the pod has the pool's default image.
* `up --harness claude` now refuses a pod without Claude Code at the set-up stage and removes it: run `install-claude-code` in the project's set-up or image, or give `--latest` where the project's update installs it.
* `up` brings the session's harness on the pod to the version this release pins, an older one too, before the workflow package and the harness settings. A download that has not started in 30 seconds or finished in 3 minutes is given up, and `up` warns and keeps the pod's version; so does a new version whose `--version` fails. A pod without the harness gets none, and `--latest` skips it.
