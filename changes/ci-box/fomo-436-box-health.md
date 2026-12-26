MINOR
`ci-box memory` on a central Droplet and on a product box also sends its reading to the central broker with the box's driver login; a send that fails is one line on stderr and the command still succeeds. A one-box Droplet sends nothing. The central Droplet must be started again for its broker to take the readings.
