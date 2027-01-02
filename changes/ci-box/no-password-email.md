PATCH
- A new server no longer makes DigitalOcean email a root password: `start` registers one ssh key with the account, named `fomo-no-private-half`, and names it for each Droplet. Nothing signs in with it, and its private half is never written. Leave the key in the account; a start makes it again when it is gone.
- The set-up clears the "must be changed" mark on root's password, which made root's sessions and cron jobs fail. A server that already runs is mended at its next update.
