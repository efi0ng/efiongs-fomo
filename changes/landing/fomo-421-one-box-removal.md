MINOR
A project's test, suite and checks run on its product box only, and the Factory's release lives in a folder of its own only.

Removed: `landing run`; running `landing test`, `suite` or `scheduled-check` without `--box-jobs` and `--factory` (they now refuse the command line and run nothing); the daemon's own test, suite and check runs; and the self-update's install into each project's copy, with the `daemon check` note about copies on different releases. A daemon file must name every project's `box` and, in an `[update]` table, `release`: one that does not is refused by name. The file a central Droplet's set-up writes has both.

A self-update whose install fails after placing the new package puts the earlier one back.
