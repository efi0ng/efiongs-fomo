#!/bin/bash
# The pinned downloads of the base target, each checked against its publisher's sha256 before it is unpacked. The build
# arguments NAME_URL and NAME_SHA256 are in the environment.
set -euo pipefail
work=$(mktemp -d)
fetch() { # fetch URL SHA256 FILE
  curl -fsSL --retry 3 "$1" -o "$3"
  echo "$2  $3" | sha256sum -c -
}

fetch "$NODE_URL" "$NODE_SHA256" "$work/node.tar.gz"
mkdir -p /opt/node24
tar -xzf "$work/node.tar.gz" --no-same-owner -C /opt/node24 --strip-components=1
ln -s /opt/node24/bin/node /opt/node24/bin/npm /opt/node24/bin/npx /usr/local/bin/

fetch "$GO_URL" "$GO_SHA256" "$work/go.tar.gz"
tar -xzf "$work/go.tar.gz" --no-same-owner -C /usr/local
ln -s /usr/local/go/bin/go /usr/local/go/bin/gofmt /usr/local/bin/

program() { # program NAME URL SHA256: the download is the program, or a .tar.gz that holds a file of that name
  fetch "$2" "$3" "$work/$1.download"
  local file="$work/$1.download"
  case $2 in
    *.tar.gz)
      mkdir "$work/$1.d"
      tar -xzf "$file" --no-same-owner -C "$work/$1.d"
      file=$(find "$work/$1.d" -type f -name "$1")
      ;;
  esac
  install -m 0755 "$file" "/usr/local/bin/$1"
}
program rg "$RG_URL" "$RG_SHA256"
program fd "$FD_URL" "$FD_SHA256"
program jq "$JQ_URL" "$JQ_SHA256"
program gitleaks "$GITLEAKS_URL" "$GITLEAKS_SHA256"
program cistore "$CISTORE_URL" "$CISTORE_SHA256"
program needs-you "$NEEDS_YOU_URL" "$NEEDS_YOU_SHA256"
rm -rf "$work"
