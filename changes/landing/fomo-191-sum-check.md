PATCH
* The pinned `pod-check` download is checked by comparing the sum `sha256sum` prints with the pinned one, so the reading command works with the GNU and the macOS `sha256sum` (macOS has no `--status`). A wrong sum is still never kept or run.
