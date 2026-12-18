PATCH
A pod the pool starts with its own start script (RunPod, and Vast in `args` mode) now reaps its dead processes: the script ends with a bash loop that waits on a short `sleep` instead of `exec sleep infinity`, so an orphan that ends leaves no zombie in `/proc`. Pods started before the release keep the old script until they are removed.
