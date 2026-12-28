#!/bin/bash
# pod-image.sh base|factory [BASE_REF]: one target of the pod image in the `Pod image` workflow. A tag the registry holds is
# not built or pushed again, only held to own_checks, which may be newer than the image; else the image is built, tested
# with the network off (the factory with the review's commands too), its layers checked and it is pushed, when PUSH is true
# (a pull request from a fork may not push). The factory is built on BASE_REF, the base in the registry, when there is one.
set -euo pipefail
target=$1
base=${2:-}
podimage() { go run ./internal/podimage "$@"; }

# What smoke.sh cannot check, since products run it in their own images, where Python may be wanted: the Factory's two hold
# no Python, on the PATH or off it, and one OpenCode program (a hard link to it counts once). A program is a native binary:
# another file of that name, such as a shell completion, is none. A scan of the filesystem that does not finish fails.
own_checks='
failed=0 python=() programs=()
scan=$(find / -xdev \( -type f -o -type l \) \( -name "python*" -o -name "pypy*" -o -name "pip*" -o -name opencode -o -name opencode.exe \) -printf "%y %p\n") || { echo "FAIL the scan of the filesystem did not finish"; failed=1; }
while read -r type path; do
  name=${path##*/}
  if [ "$name" = opencode ] || [ "$name" = opencode.exe ]; then
    [ "$type" = f ] || continue
    magic=$(od -An -tx1 -N4 "$path") && line=$(stat -c "%d:%i %s bytes %n" "$path") || { echo "FAIL cannot read $path"; failed=1; continue; }
    case $magic in " 7f 45 4c 46" | " 4d 5a "*) programs+=("$line") ;; esac
  elif [[ $name =~ ^(python|pypy|pip)[0-9.]*t?$ ]] && [ -f "$path" ] && [ -x "$path" ]; then
    python+=("$path")
  fi
done <<<"$scan"
if [ ${#python[@]} = 0 ]; then echo "ok   no python, python3 or pip"; else echo "FAIL the image holds Python:" "${python[@]}"; failed=1; fi
if [ "$(printf "%s\n" "${programs[@]}" | cut -d" " -f1 | sort -u | grep -c .)" = 1 ]; then echo "ok   one OpenCode program"; else echo "FAIL not one OpenCode program"; failed=1; fi
printf "%s\n" "${programs[@]}"
exit $failed
'

ref=$(podimage ref -target "$target")
echo "$target: $ref"
choice=push
if [ "$PUSH" = true ]; then
  choice=$(podimage registry -ref "$ref")
fi
if [ "$choice" = skip ]; then
  echo "$ref is in the registry: nothing is built"
  docker run --rm --network none "$ref" bash -c "$own_checks"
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
  "${smoke[@]}" "$ref" bash -c "$own_checks"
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
