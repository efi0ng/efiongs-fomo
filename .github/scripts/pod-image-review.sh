#!/bin/bash
# pod-image-review.sh REF: the commands of review.toml, run in the Factory's image REF with the network off. REF is pulled when
# this run did not build it.
set -euo pipefail
commands="${RUNNER_TEMP:?}/pod-image/review"
go run ./internal/podimage review -dir "$commands"
docker run --rm --network none --volume "$PWD:/src:ro" --volume "$commands:/commands:ro" "$1" \
  bash /src/.github/scripts/pod-image-review-run.sh
