PATCH
* With no `reading_command`, a pod is read with the release's pinned `pod-check` (linux-amd64): the reading command fetches it to `/work/bin/pod-check` from the pinned suite's release, checks its sha-256, then runs `pod-check reading`. The pod image needs `curl` and `sha256sum`, not `pod-check`. A release whose package pins no `pod-check` stops the job before it rents.
* A pod dropped at its ready limit is named with the last read that failed on its own (for example `exit status 127`), not with the read the limit cut off (`i/o timeout`).
