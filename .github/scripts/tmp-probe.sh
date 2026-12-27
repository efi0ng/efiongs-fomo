#!/bin/bash
# TEMPORARY: an older OpenCode in the base image, the update run once as the work user, then what the launcher's path starts.
set -euo pipefail
as() { setpriv --reuid=agent --regid=agent --init-groups env -C /home/agent HOME=/home/agent USER=agent bash -c "$1"; }
started() { as "$(cat /probe/path.sh)
command -v opencode; opencode --version; readlink -f \"\$(command -v opencode)\""; }
echo "== put in an older OpenCode"
as 'PATH=/opt/node24/bin:$PATH npm install -g --no-fund --no-audit @opencode/cli@2.6.6'
started
echo "== the update"
as "$(cat /probe/update.sh)"
echo "== after it"
started
ls -l /opt/agent-tools/bin
echo "== a second run downloads nothing"
as "$(cat /probe/update.sh)"
echo "== a later npm install -g still replaces the link"
as 'PATH=/opt/node24/bin:$PATH npm install -g --no-fund --no-audit @opencode/cli@2.6.6'
started
echo "== the registry silent: the update again, with no network to it"
as "npm_config_registry=http://10.255.255.1/; export npm_config_registry
$(cat /probe/update.sh)"
started
