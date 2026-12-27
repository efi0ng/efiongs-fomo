#!/bin/bash
# pod-image.sh base|factory [BASE_REF]: one target of the pod image in the `Pod image` workflow. A tag the registry holds is
# left alone; else the image is built, tested with the network off (the factory with the review's commands too), its layers
# checked and it is pushed, when PUSH is true (a pull request from a fork may not push). The factory is built on BASE_REF,
# the base in the registry, when there is one.
set -euo pipefail
target=$1
base=${2:-}
podimage() { go run ./internal/podimage "$@"; }

ref=$(podimage ref -target "$target")
echo "$target: $ref"
choice=push
if [ "$PUSH" = true ]; then
  choice=$(podimage registry -ref "$ref")
fi
if [ "$choice" = skip ]; then
  echo "$ref is in the registry: nothing is built"
  # The workflow runs the review's commands in the registry's image; one built here has had them below.
  [ "$target" != factory ] || echo "factory=$ref" >> "$GITHUB_OUTPUT"
else
  context="${RUNNER_TEMP:?}/pod-image/$target"
  podimage context -target "$target" -dir "$context"
  build=(docker build --provenance=false --target "$target" --tag "$ref")
  while IFS= read -r arg; do build+=(--build-arg "$arg"); done < "$context/build-args"
  if [ -n "$base" ]; then build+=(--build-context "base=docker-image://$base"); fi
  "${build[@]}" "$context"

  smoke=(docker run --rm --network none)
  if [ "$target" = factory ]; then
    "${smoke[@]}" --volume "$PWD:/src:ro" "$ref" bash /opt/pod-image/smoke.sh /src
  else
    "${smoke[@]}" "$ref" bash /opt/pod-image/smoke.sh
  fi
  docker save "$ref" | podimage layers
  [ "$target" != factory ] || bash .github/scripts/pod-image-review.sh "$ref"

  if [ "$PUSH" = true ]; then
    # Asked again: the build took minutes, in which another run may have pushed the tag.
    choice=$(podimage registry -ref "$ref")
    if [ "$choice" = push ]; then docker push "$ref"; fi
  fi
fi
if [ "$PUSH" = true ]; then
  podimage size -ref "$ref"
  # The factory is built on the base that is in the registry.
  [ "$target" != base ] || echo "base=$ref" >> "$GITHUB_OUTPUT"
fi
