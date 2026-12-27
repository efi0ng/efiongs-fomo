#!/bin/bash
# TEMPORARY probes of FOMO-455, reverted by the next commit. Nothing here can push an image.
set -euo pipefail
base=$(go run ./internal/podimage ref -target base)
factory=$(go run ./internal/podimage ref -target factory)
commands="$RUNNER_TEMP/commands"
go run ./internal/podimage review -dir "$commands"
cat > "$RUNNER_TEMP/review.sh" <<'IN'
set -euo pipefail
export REVIEW_ROOT=/work/review/probe
mkdir -p "$REVIEW_ROOT"; cp -a /src "$REVIEW_ROOT/repo"; cd "$REVIEW_ROOT/repo"
[ ! -f /commands/want-go ] || sed -i "s/^go 1\.27\.5$/go $(cat /commands/want-go)/" go.mod
script() { printf 'set -o pipefail; %s' "$(cat "/commands/$1")"; }
as_work_user() { setpriv --reuid=agent --regid=agent --init-groups env HOME=/home/agent USER=agent bash -c "$1"; }
for s in setup install check; do echo "== $s"; SECONDS=0; bash -c "$(script $s)"; echo "== $s took ${SECONDS}s"; done
echo "== report"; as_work_user "$(script report)"
echo "== work user"
as_work_user 'mkdir catch && printf "%s\n" "package catch" "import (\"testing\"; _ \"github.com/BurntSushi/toml\")" "func TestImage(t *testing.T) {}" > catch/image_test.go'
as_work_user "$(script test)"
echo "== where"
ls -ld "$REVIEW_ROOT/go" "$REVIEW_ROOT/node"
"$REVIEW_ROOT/go/bin/go" env GOROOT GOMODCACHE
if [ -d /usr/local/go ]; then echo "not root's in /usr/local/go: $(find /usr/local/go ! -user root | wc -l)"; fi
if [ -d /opt/gomodcache ]; then echo "not agent's in /opt/gomodcache: $(find /opt/gomodcache ! -user agent | wc -l)"; fi
IN
run() { # run IMAGE COMMANDS
  docker run --rm --volume "$PWD:/src:ro" --volume "$2:/commands:ro" --volume "$RUNNER_TEMP/review.sh:/review.sh:ro" "$1" bash /review.sh
}

echo "######## claim 2: the factory image, network on, other wanted versions of Go, Node and OpenCode"
other="$RUNNER_TEMP/other"; cp -r "$commands" "$other"
sed -i 's/^GO_VERSION=1\.27\.5 /GO_VERSION=1.27.4 /; s/^GO_SHA256=[0-9a-f]* /GO_SHA256=7226736c2339719cda28fbf3a54d71aa63bcefe376e98cef00034268dab24840 /' "$other/setup"
sed -i 's/24\.23\.0/24.22.0/g; s/^NODE24_SHA256=[0-9a-f]* /NODE24_SHA256=cc2f601cee82d9a5a233302fe307abc600727035fd7d2c3a3571755989e95008 /' "$other/install"
sed -i 's/2\.6\.7/2.6.6/g' "$other/install" "$other/check"
diff -r "$commands" "$other" || true
echo 1.27.4 > "$other/want-go"   # as a branch that wants that Go would have it in go.mod
run "$factory" "$other"

echo "######## today's kind of image: plain Ubuntu with none of the tools, network on, the commands unchanged"
run "ubuntu:24.04@sha256:541f4bc68ba6724c7bbf055e3f8e9fd1be134f690a5521a22e7904249ed82f09" "$commands"

echo "######## claim 4: dev-pod.toml's update commands in the base image, as the work user, with a login's environment"
opencode=$(sed -n 's/^opencode = "\(.*\)"$/\1/p' dev-pod.toml)
claude=$(sed -n 's/^claude = "\(.*\)"$/\1/p' dev-pod.toml)
[ -n "$opencode" ] && [ -n "$claude" ]
docker run --rm --env OPENCODE_UPDATE="$opencode" --env CLAUDE_UPDATE="$claude" "$base" bash -c '
  set -euo pipefail
  login() { setpriv --reuid=agent --regid=agent --init-groups env -i -C /home/agent HOME=/home/agent PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin bash -c "$1"; }
  login "npm install -g --no-fund --no-audit @opencode/cli@2.6.6 >/dev/null && opencode --version"
  echo "+ $OPENCODE_UPDATE"; login "$OPENCODE_UPDATE"
  login "opencode --version; readlink -f \$(command -v opencode); ls -l \$(readlink -f \$(command -v opencode))"
  echo "+ $CLAUDE_UPDATE"; login "$CLAUDE_UPDATE"
  login "claude --version; command -v claude"'
