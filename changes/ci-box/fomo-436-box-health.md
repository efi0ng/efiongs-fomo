MINOR
`ci-box memory` on a central Droplet and on a product box also sends its reading to the central broker with the box's driver login; a send that fails is one line on stderr and the command still succeeds. A one-box Droplet sends nothing. The central Droplet must be started again for its broker to take the readings.

`ci-box start --product P` on a live product box that is up no longer refuses: where its job service does not answer, it gives the box the central Droplet's logins and broker address with no rebuild, has the box's set-up apply them and starts its self-update. Where the job service answers, nothing changes. With `--region`, `--size` or `--ref` it is refused as before.

With a box file, `ci-box start` of the central Droplet now goes on to each product box once the Droplet is ready: one that is up is given the new logins, one with no Droplet is built. A box that fails does not stop the next or take the central Droplet down; the command then fails and names each such box and the command to run. The central Droplet and the product boxes share one 170-minute limit.
