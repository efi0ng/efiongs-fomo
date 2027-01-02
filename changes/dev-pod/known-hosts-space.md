PATCH

- `dev-pod up` and `dev-pod target session` start their session, and the ssh line `up` prints works as pasted, when the path of the known-hosts file has a space (on a Mac it is under `Application Support`). Before, ssh refused with "Host key verification failed".
