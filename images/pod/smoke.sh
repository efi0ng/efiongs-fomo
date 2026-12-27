#!/bin/bash
# smoke.sh [SOURCE]: the image's test, run as root with the network off:
#   docker run --rm --network none <base> bash /opt/pod-image/smoke.sh
#   docker run --rm --network none -v "$PWD:/src:ro" <factory> bash /opt/pod-image/smoke.sh /src
# It starts the ssh server as the pool's boot does and runs every check in a login of the work user by ssh, which sees no
# Dockerfile ENV. With SOURCE (the Factory's checkout) it also builds the Factory's code with the image's libraries.
# Any FAIL line makes the exit status 1.
. /opt/pod-image/versions.env
src=${1:-}
failed=0
report() { # report "what" "command" STATUS OUTPUT
  if [ "$3" = 0 ]; then echo "ok   $1"; else echo "FAIL $1: $2"; tail -n 30 <<<"$4"; failed=1; fi
}
root() { local out; out=$(bash -c "$2" 2>&1); report "$1" "$2" $? "$out"; }
check() { local out; out=$(login "$2" 2>&1); report "$1" "$2" $? "$out"; }

# First: before a later check runs npm or makes keys.
root "no npm cache is kept" "[ ! -e /root/.npm ] && [ ! -e /home/agent/.npm ]"
root "no ssh host keys in the image" "! ls /etc/ssh/ssh_host_*"
root "root's links lead to the driver and the browsers" \
  "[ -e /root/.cache/ms-playwright-go/$PLAYWRIGHT_VERSION/package/cli.js ] && [ -n \"\$(ls /root/.cache/ms-playwright/)\" ]"

ssh-keygen -A >/dev/null && mkdir -p /run/sshd && /usr/sbin/sshd -o PasswordAuthentication=no || { echo "FAIL the ssh server does not start"; exit 1; }
ssh-keygen -q -t ed25519 -N '' -f /tmp/smoke-key
install -d -m 700 -o agent -g agent /home/agent/.ssh
install -m 600 -o agent -g agent /tmp/smoke-key.pub /home/agent/.ssh/authorized_keys
login() { ssh -i /tmp/smoke-key -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR agent@127.0.0.1 "$1"; }

check "a login by ssh" "[ \"\$(id -un)\" = agent ]"
check "node is $NODE_VERSION, from /opt/node24" "[ \"\$(node --version)\" = v$NODE_VERSION ] && [ \"\$(readlink -f \"\$(command -v node)\")\" = /opt/node24/bin/node ] && npm --version"
check "go is $GO_VERSION" "[ \"\$(go env GOVERSION)\" = go$GO_VERSION ]"
check "opencode is $OPENCODE_VERSION" "[ \"\$(opencode --version)\" = 'opencode v$OPENCODE_VERSION' ]"
check "rg, fd, jq and gitleaks at their pins" \
  "rg --version | grep -qF 'ripgrep $RG_VERSION' && [ \"\$(fd --version)\" = 'fd $FD_VERSION' ] && [ \"\$(jq --version)\" = jq-$JQ_VERSION ] && [ \"\$(gitleaks version)\" = $GITLEAKS_VERSION ]"
check "cistore and needs-you run" "cistore --version && needs-you --version"
check "python with venv and pip" "python --version && python3 -m venv /tmp/venv && /tmp/venv/bin/pip --version"
check "what the boot, the guard, the launcher and a review call" \
  "for p in git curl xz tmux ssh-keygen setsid nohup timeout setpriv getent bash install-claude-code; do command -v \$p >/dev/null || { echo no \$p; exit 1; }; done; [ -x /usr/sbin/sshd ]"
check "the work user can update each harness: npm's prefix is its own folder, and each name on the PATH leads into it" \
  "[ \"\$(npm prefix -g)\" = /opt/agent-tools ] && [ -w /opt/agent-tools/lib/node_modules ] && [ -O \"\$(readlink -f \"\$(command -v opencode)\")\" ] && [ \"\$(readlink /usr/local/bin/claude)\" = /opt/agent-tools/bin/claude ]"
check "Claude Code's updater is off for a login (managed settings)" "jq -e '.env.DISABLE_AUTOUPDATER == \"1\"' /etc/claude-code/managed-settings.json"
check "OpenCode's updater is off (its config in the home)" "jq -e '.autoupdate == false' ~/.config/opencode/opencode.json"
check "a failed install-claude-code ends non-zero and names the reason" \
  "out=\$(npm_config_fetch_retries=0 install-claude-code 2>&1); s=\$?; echo \"status \$s: \$out\"; [ \$s != 0 ] && grep -qF 'install-claude-code: npm could not install @anthropic-ai/claude-code@$CLAUDE_VERSION: ' <<<\"\$out\""
launch="const p = require('./package');
(async () => { for (const kind of [p.chromium, p.webkit]) { const b = await kind.launch(); const page = await b.newPage(); await page.setContent('<p>ok</p>'); await b.close(); } })().catch(e => { console.error(e.message); process.exit(1); });"
check "Chromium and WebKit start from Playwright's default places, with no variable" \
  "[ -z \"\${PLAYWRIGHT_BROWSERS_PATH:-}\${PLAYWRIGHT_DRIVER_PATH:-}\" ] && cd ~/.cache/ms-playwright-go/$PLAYWRIGHT_VERSION && ./node -e $(printf '%q' "$launch")"
check "nothing in the home is root's" "[ -z \"\$(find ~ ! -user agent | head -n 1)\" ]"

if [ -n "$src" ]; then
  check "the module cache is filled, named and the work user's" "[ \"\$(GOENV=off go env GOMODCACHE)\" = /opt/gomodcache ] && [ -w /opt/gomodcache/cache/download ]"
  check "the Factory's code builds" "cd $src && go build -buildvcs=false ./..."
  # `go run package@version` asks for the module's version list even when everything is cached: with no network it is told
  # to read the cache's own, for this command only (the image configures no proxy).
  check "staticcheck runs" "cd $src && GOFLAGS=-buildvcs=false GOPROXY=file:///opt/gomodcache/cache/download go run $STATICCHECK ./..."
  check "playwright-go starts both browsers" "cd $src/browsertest && GOFLAGS=-buildvcs=false go test -count=1 -run '^TestPodMarkupIsDrawnAsText$' -v ./..."
fi
exit $failed
