PATCH

A final `plan submit` with new commits now takes the draft pull request out of draft before it pushes, not after, so new commits get one check run with the required name and an approved pull request no longer stays blocked. If the push then fails, the pull request is no longer a draft, is still on its old commit and has auto-merge off: run submit again to finish it. A draft with auto-merge on is refused.
