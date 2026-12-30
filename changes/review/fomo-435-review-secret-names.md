MINOR

A repository's review settings no longer choose which secrets `review answer` sends to a review's pod.

* The model key of a desk review comes from the secret the daemon file's `[[reviews.repo]]` names in the new key `model_key_secret`. A daemon file with no `model_key_secret` has no paid fallback: its reviews run on the subscription only, and one asked for while the subscription cannot be used is answered "not run".
* The deploy key of a desk review comes from the repository's `deploy_key_file`, or the `--deploy-key-file` given to `answer`. `model_key_env` and `deploy_key_env` of the settings are not read by the desk.
* A repository whose settings give no `[model_login]` subject is answered "not run", and nothing is leased.
* `review run` takes `--model-key-secret NAME` (also empty) to choose the keys the same way, and then refuses a config with no `[model_login]` subject, so the paid key is only the subscription's fallback. Without the flag, `run` and `session` read their keys as before.

A review's record always goes to one fixed folder, so no folder name in a repository's settings chooses where a desk review writes, or stops a review.

* `review answer` writes a run's record to `<dir>/tmp/review/records` and uploads it to `ci-logs/catching/<run id>/`. It ignores `record_dir`, `git.record_ref`, `git.record_folder` and `[store] prefix`; a repository that asks for a records branch gets none from the desk.
* `review ask` and `ask --fetch` read `ci-logs/catching/<run id>/`, and no longer refuse a config with `git.record_ref`: they keep their copy in `tmp/review/_records`.
* `record_dir` is optional: with none and no `git.record_ref`, a record goes to `tmp/review/_records` below the folder `review` runs in. `[store] prefix` is optional and ignored.

A relative `dir` of the daemon file's `[reviews]` is made absolute, so the review's child finds its settings and prompts.

* A file in a pod's record whose name leaves the record's folder (`../..`, an absolute path, a backslash or a drive letter) is left out, so a repository's commands cannot write elsewhere on the machine that keeps the record.
* Keys are removed from the names of a record's files too.
* A `[store]` holding only the ignored `prefix` no longer asks for the four variable names.
