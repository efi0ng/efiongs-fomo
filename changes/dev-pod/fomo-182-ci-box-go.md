PATCH
No change in what it does: the caller's SSH key is now written by the shared private-file writer (`internal/privatefile`): staged with its final rights, then renamed, and never over a key that appeared since it was read.
