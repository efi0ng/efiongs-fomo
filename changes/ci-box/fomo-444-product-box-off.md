MINOR
A product box with no Droplet is off. A central `ci-box start` refreshes the product boxes that are up and no longer builds a missing one: only `ci-box start --product P` builds it. `ci-box status` says `off` for such a box, with that command, where it said `down`.
