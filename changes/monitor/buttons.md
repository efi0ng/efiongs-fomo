MINOR
The Monitor's buttons run, with no Python. Each one runs the Factory's own command through the launcher (`.fomo-bin/fomo`) of the checkout of the project it belongs to: Start, Stop, Stop after this run and Stop now on the Droplet (`ci-box`), and Drop and the forced Drop of a session's pod (`dev-pod drop`). Stop while the Droplet starts ends the running Start and everything it started, then runs `ci-box stop --force` and says when something is left in DigitalOcean or that it is not known. Remove machine takes a review or landing pod a warning names off its provider, after looking it up again, and refuses any name that does not begin as a listed project's pods do.

A command runs apart from the window through a hidden command of the Monitor's own program (`monitor detached ...`; it is not in the usage and a person does not run it). It writes the command's log in the state folder's `logs` (a header line, `# pid`, `# exit`), keeps the command going when the window closes and, at the command's time limit, ends it and everything it started and says so in the log. The limits are never shorter than a wait the command makes (`ci-box stop --wait` runs up to 90 minutes). A press runs only a button the latest readings offer; anything else is refused with its reason.

On Windows every button is offered. On a Mac a project's buttons are offered only where its checkout holds the launcher. Linux has no window.

`internal/jobs` can now start a command as a tree with a hidden console (used by the Monitor); the job runner and every other caller start theirs as before.
