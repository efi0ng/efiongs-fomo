#!/bin/bash
# pod-image-review.sh REF: the commands of review.toml, run in the Factory's image REF with the network off, then again with
# another OpenCode version wanted than the image's, which cannot then be downloaded. REF is pulled when this run did not
# build it.
set -euo pipefail
commands="${RUNNER_TEMP:?}/pod-image/review"
go run ./internal/podimage review -dir "$commands"
run() { # run COMMANDS_DIR [ENV...]
  docker run --rm --network none "${@:2}" --volume "$PWD:/src:ro" --volume "$1:/commands:ro" "$ref" \
    bash /src/.github/scripts/pod-image-review-run.sh
}
ref=$1
run "$commands"

echo "== another OpenCode version wanted"
other=99.0.0
pinned=$(grep -oE 'want=[0-9.]+' "$commands/check" | cut -d= -f2)
cp -r "$commands" "$commands-other"
sed -i "s/${pinned//./\\.}/$other/g" "$commands-other/install" "$commands-other/check"
run "$commands-other" --env "OTHER_WANTED=$other"
