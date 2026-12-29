MINOR

A product box has one more job, `box-update-<box>`, which takes no argument and starts its self-update, and its sudo rule allows that one command. It looks for a newer Factory release every 20 minutes, not hourly, still first 5 minutes after boot. A plain trial box has no such job.
