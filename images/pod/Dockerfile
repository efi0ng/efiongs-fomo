# The Factory's pod image, two targets: `base` (what a pod's boot, guard, launcher and review need; it names no project) and
# `factory` (base plus the Go libraries the Factory's code uses). Built from a context that `internal/podimage context` writes,
# with the build arguments it writes: every version and checksum is one of internal/devpod/pins or a go.mod.
FROM ubuntu:24.04@sha256:541f4bc68ba6724c7bbf055e3f8e9fd1be134f690a5521a22e7904249ed82f09 AS base

ARG NODE_VERSION NODE_URL NODE_SHA256
ARG GO_VERSION GO_URL GO_SHA256
ARG RG_VERSION RG_URL RG_SHA256
ARG FD_VERSION FD_URL FD_SHA256
ARG JQ_VERSION JQ_URL JQ_SHA256
ARG GITLEAKS_VERSION GITLEAKS_URL GITLEAKS_SHA256
ARG CISTORE_VERSION CISTORE_URL CISTORE_SHA256
ARG NEEDS_YOU_VERSION NEEDS_YOU_URL NEEDS_YOU_SHA256
ARG OPENCODE_VERSION CLAUDE_VERSION PLAYWRIGHT_GO_VERSION
ARG DEBIAN_FRONTEND=noninteractive

LABEL org.opencontainers.image.source=https://github.com/efi0ng/efiongs-fomo

# openssh-server's install makes host keys: they go in the same RUN, since a later one only hides them. apt's lists stay, so a
# project's set-up can `apt-get install` without an update.
RUN set -eux; \
    apt-get update -qq; \
    apt-get install -y -qq --no-install-recommends ca-certificates curl git openssh-client openssh-server \
      tmux xz-utils; \
    apt-get clean; \
    rm -f /etc/ssh/ssh_host_*; \
    useradd -m -s /bin/bash agent

COPY install-tools.sh /tmp/install-tools.sh
RUN bash /tmp/install-tools.sh && rm /tmp/install-tools.sh

# Playwright's driver and browsers, at the version of browsertest/go.mod, with their system libraries. Only root and the work
# user get links at Playwright's default places (a login by ssh needs no variable); the ENV is for a GitHub container job,
# whose home is elsewhere.
COPY browsertest/go.mod browsertest/go.sum /tmp/pw/module/
RUN set -eux; \
    cd /tmp/pw/module; \
    HOME=/tmp/pw/home GOPATH=/tmp/pw/gopath GOMODCACHE=/tmp/pw/mod GOCACHE=/tmp/pw/cache GOFLAGS=-modcacherw GOTOOLCHAIN=local \
    PLAYWRIGHT_DRIVER_PATH=/opt/playwright/driver PLAYWRIGHT_BROWSERS_PATH=/opt/playwright/browsers \
      go run github.com/mxschmitt/playwright-go/cmd/playwright install --with-deps chromium webkit; \
    apt-get clean; \
    version="$(/opt/playwright/driver/node /opt/playwright/driver/package/cli.js --version | awk '{print $2}')"; \
    [ -n "$version" ]; \
    for home in /root /home/agent; do \
      mkdir -p "$home/.cache/ms-playwright-go"; \
      ln -s /opt/playwright/driver "$home/.cache/ms-playwright-go/$version"; \
      ln -s /opt/playwright/browsers "$home/.cache/ms-playwright"; \
    done; \
    chown -R agent:agent /opt/playwright /home/agent/.cache; \
    mkdir -p /opt/pod-image; \
    echo "PLAYWRIGHT_VERSION=$version" > /opt/pod-image/versions.env; \
    rm -rf /tmp/pw
ENV PLAYWRIGHT_DRIVER_PATH=/opt/playwright/driver PLAYWRIGHT_BROWSERS_PATH=/opt/playwright/browsers

# The harnesses' folder belongs to the work user, so it can update them without root (its ~/.npmrc points npm there).
RUN mkdir -p /opt/agent-tools && chown agent:agent /opt/agent-tools
USER agent
# npm installs OpenCode's program for every x64 kind and `opencode` runs one, so the other builds go in the same RUN (a later
# one only hides them), with the library the install's own `opencode --version` leaves in /tmp.
RUN set -eux; \
    export HOME=/home/agent; \
    mkdir -p "$HOME/.config/opencode"; \
    echo "prefix=/opt/agent-tools" > "$HOME/.npmrc"; \
    echo '{"$schema": "https://opencode.ai/config.json", "autoupdate": false}' > "$HOME/.config/opencode/opencode.json"; \
    PATH="/opt/agent-tools/bin:$PATH" npm install -g --no-fund --no-audit --cache /tmp/npm-cache "@opencode/cli@$OPENCODE_VERSION"; \
    rm -rf /tmp/npm-cache "$HOME/.npm" /tmp/node-compile-cache /tmp/.bun-*.so \
      /opt/agent-tools/lib/node_modules/@opencode/cli/node_modules/@opencode/cli-linux-x64-*
USER root

# Claude Code's updater is off by a managed settings file, which a user cannot override, although the image holds no Claude
# Code: install-claude-code adds it. Its link leads nowhere until then, because the work user cannot write /usr/local/bin.
COPY --chmod=0755 install-claude-code /usr/local/bin/install-claude-code
COPY smoke.sh /opt/pod-image/smoke.sh
RUN set -eux; \
    mkdir -p /etc/claude-code; \
    printf '{"env": {"DISABLE_AUTOUPDATER": "1"}}\n' > /etc/claude-code/managed-settings.json; \
    ln -s /opt/agent-tools/bin/opencode /opt/agent-tools/bin/claude /usr/local/bin/; \
    printf '%s\n' \
      "NODE_VERSION=$NODE_VERSION" "GO_VERSION=$GO_VERSION" "OPENCODE_VERSION=$OPENCODE_VERSION" \
      "CLAUDE_VERSION=$CLAUDE_VERSION" "RG_VERSION=$RG_VERSION" "FD_VERSION=$FD_VERSION" "JQ_VERSION=$JQ_VERSION" \
      "GITLEAKS_VERSION=$GITLEAKS_VERSION" "CISTORE_VERSION=$CISTORE_VERSION" "NEEDS_YOU_VERSION=$NEEDS_YOU_VERSION" \
      "PLAYWRIGHT_GO_VERSION=$PLAYWRIGHT_GO_VERSION" >> /opt/pod-image/versions.env

# A filled module cache, not a file proxy: a proxy that answers for the checksum database becomes its only source, and newer
# libraries then fail. The network stays the source of what the cache lacks.
FROM base AS factory
ARG STATICCHECK
COPY --chown=agent:agent go.mod go.sum /tmp/mods/root/
COPY --chown=agent:agent browsertest/go.mod browsertest/go.sum /tmp/mods/browsertest/
RUN mkdir /opt/gomodcache && chown agent:agent /opt/gomodcache
USER agent
RUN set -eux; \
    export HOME=/home/agent GOMODCACHE=/opt/gomodcache GOCACHE=/tmp/go-build GOPATH=/tmp/go-path GOTOOLCHAIN=local; \
    cd /tmp/mods/root; go mod download; \
    cd /tmp/mods/browsertest; go mod download; \
    cd /tmp; go run "$STATICCHECK" -version; \
    rm -rf /tmp/go-build /tmp/go-path "$HOME/.config/go"
USER root
# go.env in GOROOT holds where the cache is, since the review sets GOENV=off and a login sees no Dockerfile ENV.
RUN echo "GOMODCACHE=/opt/gomodcache" >> /usr/local/go/go.env && echo "STATICCHECK=$STATICCHECK" >> /opt/pod-image/versions.env
