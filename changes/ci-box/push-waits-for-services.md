PATCH

- `ci-box box push` with a changed list of computers no longer takes the list back on a healthy server. It waits up to 40 seconds for the services that end while the broker starts and come back by themselves.
