PATCH

- `ci-box box push` with a changed list of computers no longer takes the list back on a healthy server. It waits about 40 seconds at most for the services that end while the broker starts and come back by themselves.
- A push that could not put the old services right still starts the landing daemon, restarts nothing when an old file could not be put back, and changes nothing when it cannot tell which services run.
