#!/bin/bash
# Inside the Factory's image, started by pod-image-review.sh: the review's commands (the files in /commands) as `review run`
# runs them, setup, then install and check in one shell, as root in the clone, then the report and the catching tests' command
# as the work user. As there, only the report has pipefail: the tool runs the others in a further bash -c, which has not.
# Each of Go, the libraries, Node and OpenCode must come from the image, and the image's folders keep their owners. With
# OTHER_WANTED, the commands ask for that OpenCode: the image's runs and the report's first line says so.
set -euo pipefail
export REVIEW_ROOT=/work/review/image
mkdir -p "$REVIEW_ROOT"
cp -a /src "$REVIEW_ROOT/repo"
cd "$REVIEW_ROOT/repo"
script() { cat "/commands/$1"; }
as_work_user() { setpriv --reuid=agent --regid=agent --init-groups env HOME=/home/agent USER=agent bash -c "$1"; }

echo "== setup"
bash -c "$(script setup)"
echo "== install and check"
bash -c "($(script install)) && ($(script check))"
echo "== report"
report=$(as_work_user "set -o pipefail; ($(script report))")
echo "$report"
sources=('go [0-9.]+' 'go libraries' 'node [0-9.]+')
if [ -z "${OTHER_WANTED:-}" ]; then
  sources+=('opencode [0-9.]+')
else
  head -n 1 <<<"$report" | grep -qE "^opencode [0-9.]+ kept: opencode $OTHER_WANTED could not be installed: " ||
    { echo "FAIL the report does not start with the version kept in place of $OTHER_WANTED"; exit 1; }
fi
for source in "${sources[@]}"; do
  grep -qxE "$source: from the image" <<<"$report" || { echo "FAIL the report does not say '$source: from the image'"; exit 1; }
done

echo "== the catching tests' command, on a test that needs a library"
as_work_user 'printf "%s\n" "package catch" "import (\"testing\"; _ \"github.com/BurntSushi/toml\")" \
  "func TestImage(t *testing.T) {}" > catch/image_test.go'
as_work_user "$(script test)"

echo "== owners"
foreign=$(find /usr/local/go /opt/node24 ! -user root | head -n 3)
[ -z "$foreign" ] || { echo "FAIL not root's any more: $foreign"; exit 1; }
foreign=$(find /opt/gomodcache ! -user agent | head -n 3)
[ -z "$foreign" ] || { echo "FAIL not the work user's in the module cache: $foreign"; exit 1; }
echo "ok   the image's Go and Node are root's, the module cache is the work user's"
