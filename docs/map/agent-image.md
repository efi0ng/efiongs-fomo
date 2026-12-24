---
paths:
  - images/agent
---
# Agent image

## What it is
A Dockerfile (`images/agent/Dockerfile`) that adds three coding agents to a base image: Claude Code, PI (with the `pi-subagents` package) and OpenCode, each at a version the build gives, plus the Go toolchain (checked against a given SHA-256), `jq`, `tmux` and a `python` name. Every build argument is required; there are no defaults (`images/agent/README.md` lists them and what the base must hold).

* `smoke.sh`: `docker run --rm <image> bash /opt/agent-image/smoke.sh` runs as the work user with the default PATH and `/etc/environment` only, as a login by ssh sees them, and fails unless each agent prints its pinned version and the work user can update each one.

## Runs on
Any machine with Docker to build; the image runs on a rented pod ([pod-pool](pod-pool.md)). The base must be Linux amd64 and bring `curl`, `ca-certificates`, `git`, `python3`, `sha256sum`, two Node versions, a work user and an ssh server.

## Used by
The pod image a project names in its pool file (`[rental] image`, `[dev] image`); nothing in this repository builds or pushes it.

## Touches
The npm registry for the three agents, go.dev for the toolchain, and in the image: `/opt/agent-tools` (owned by the work user), `/usr/local/bin` links, `/etc/claude-code/managed-settings.json`, `/etc/environment` and the work user's `~/.npmrc` and OpenCode config.

## Gotchas
* The agents are npm packages in a folder the work user owns, so `npm install -g <package>@<version>` as that user updates one in place (`--latest` in [dev-pod](dev-pod.md)); the updated one is first on the PATH.
* Each agent's own updating is turned off by a file or setting a login by ssh reads, not a Dockerfile `ENV`, which neither a login nor a command run over ssh sees: `DISABLE_AUTOUPDATER` in Claude Code's managed settings, `PI_SKIP_VERSION_CHECK=1` in `/etc/environment`, `"autoupdate": false` in OpenCode's config.
* PI runs on a second, newer Node kept in its own folder (`PI_NODE_DIR`) and started by a small `pi` script, never put on anyone's PATH.
* The base must hold no ssh host keys in any layer (it makes them at boot): its own build removes them in the same `RUN` that makes them, since a later `RUN` only hides them and the layer keeps the keys. The build removes the npm cache.

## Avoid
* Publishing a built image: Claude Code's licence gives no right to redistribute it. No workflow here builds or pushes the image, so that no copy can come out public.

## Removed
None known.

## Quality
Not assessed.
