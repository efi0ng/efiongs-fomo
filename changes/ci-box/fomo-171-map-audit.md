MINOR
The box file may list a job of kind `map-audit`, with a `[map_audit]` table and a schedule whose task is `map-audit`.

* The job service file gets that kind, running `map-audit run` with paths and the names of secrets and settings (never a key), and taking only a run id and a card file name as arguments (`args_match`). The daemon file gets the schedule, and the box the pinned `map-audit` program. A box file without them gives the files it always did.
* `[map_audit]` names the audit's settings file and the review session settings (paths in the project), the secret that holds the App's client id, and, optionally, the model's paid key and the settings that hold the pod's and the model's caps in dollars. The App's key file is `secrets.caretaker_key_file`. Each name must be in the list the box is given from (`secrets.box`, `settings.box`).
* A job's `time_limit_seconds` shorter than the session settings allow (the wait for a pod, each stage, the second pass and the after command, and two minutes for the fetch and the release) is refused when the box file is read.
* `status` prints the schedule's line as it does every schedule's.
