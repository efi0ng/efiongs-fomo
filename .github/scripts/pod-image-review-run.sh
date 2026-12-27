#!/bin/bash
# Inside the Factory's image, started by pod-image-review.sh: the review's commands (the files in /commands) as `review run`
# runs them, setup, install and check as root in the clone, then the report and the catching tests' command as the work user.
# Each of Go, the libraries, Node and OpenCode must come from the image, and the image's folders keep their owners.
set -euo pipefail
export REVIEW_ROOT=/work/review/image
mkdir -p "$REVIEW_ROOT"
cp -a /src "$REVIEW_ROOT/repo"
cd "$REVIEW_ROOT/repo"
script() { printf 'set -o pipefail; %s' "$(cat "/commands/$1")"; }
as_work_user() { setpriv --reuid=agent --regid=agent --init-groups env HOME=/home/agent USER=agent bash -c "$1"; }

echo "== setup"
bash -c "$(script setup)"
echo "== install and check"
bash -c "$(script install)"
bash -c "$(script check)"
echo "== report"
report=$(as_work_user "$(script report)")
echo "$report"
for source in 'go [0-9.]+' 'go libraries' 'node [0-9.]+' 'opencode [0-9.]+'; do
  grep -qxE "$source: from the image" <<<"$report" || { echo "FAIL the report does not say '$source: from the image'"; exit 1; }
done

echo "== the catching tests' command, on a test that needs a library"
as_work_user 'mkdir catch && printf "%s\n" "package catch" "import (\"testing\"; _ \"github.com/BurntSushi/toml\")" \
  "func TestImage(t *testing.T) {}" > catch/image_test.go'
as_work_user "$(script test)"

echo "== owners"
foreign=$(find /usr/local/go /opt/node24 ! -user root | head -n 3)
[ -z "$foreign" ] || { echo "FAIL not root's any more: $foreign"; exit 1; }
foreign=$(find /opt/gomodcache ! -user agent | head -n 3)
[ -z "$foreign" ] || { echo "FAIL not the work user's in the module cache: $foreign"; exit 1; }
echo "ok   the image's Go and Node are root's, the module cache is the work user's"
