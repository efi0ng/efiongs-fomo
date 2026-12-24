# Agent image

A Dockerfile that adds two coding agents to a base image: Claude Code and OpenCode, each at a version you give. It also adds the Go toolchain, `jq`, `tmux` and a `python` name. The agents are installed so that the work user can update them without root, and each one's own updating is turned off.

## What the base must hold

* Linux on amd64, with `curl`, `ca-certificates`, `git`, `python3` and `sha256sum`.
* A Node and npm on the default PATH.
* A non-root work user with a home folder (`WORK_USER`), and an ssh server for the sessions. A login by ssh must read `/etc/environment` (the usual `pam_env`).
* No ssh host keys in any layer: the base makes them at boot.

## Build

Every argument is required. There are no defaults.

```
docker build \
  --build-arg BASE_IMAGE=<base image> \
  --build-arg WORK_USER=<user> \
  --build-arg CLAUDE_CODE_VERSION=<npm version of @anthropic-ai/claude-code> \
  --build-arg OPENCODE_VERSION=<npm version of @opencode/cli (OpenCode 2)> \
  --build-arg GO_VERSION=<for example 1.27.4> \
  --build-arg GO_SHA256=<SHA-256 of go<version>.linux-amd64.tar.gz, from go.dev/dl> \
  -t <name> images/agent
```

Test it: `docker run --rm <name> bash /opt/agent-image/smoke.sh`. It runs as the work user with the default PATH and `/etc/environment` only, as a login by ssh sees them, and fails unless each agent prints its pinned version.

## What it holds

* The agents are npm packages in `/opt/agent-tools`, a folder the work user owns, with links in `/usr/local/bin`. `~/.npmrc` points npm there, so `npm install -g <package>@<version>` as the work user updates an agent in place, and the updated one is the one on the PATH.
* Updating is off by a file or a setting a login by ssh reads, because a Dockerfile `ENV` reaches neither a login nor a command run over ssh:
  * Claude Code: `DISABLE_AUTOUPDATER` in `/etc/claude-code/managed-settings.json`, which every session on the machine reads and a user cannot override.
  * OpenCode: `"autoupdate": false` in `~/.config/opencode/opencode.json`.
* The work user's home and the tools folder hold nothing that root owns, and no npm cache is kept.

## Do not publish the built image

Claude Code's licence gives no right to redistribute it, so a built image is for its builder's own use: keep the package private. This repository has no workflow that builds or pushes the image, so that no copy can come out public.
