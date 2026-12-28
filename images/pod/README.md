# The pod image

One Dockerfile, two images, pushed to `ghcr.io/efi0ng/fomo-pod` by the `Pod image` workflow:

| Target | Tag | What it is |
| --- | --- | --- |
| `base` | `<hash>` | What a pod's boot, guard, launcher and review need. It names no project, and products build on it. |
| `factory` | `factory-<hash>` | `base` plus the Go libraries the Factory's code uses. It is for the Factory's own work. |

A tag is a hash of that target's inputs (line endings read as LF), so an unchanged image is not built again and a tag is never overwritten. `go run ./internal/podimage ref -target base` prints the name and tag this checkout stands for.

## What the base holds

Ubuntu 24.04, for Linux on amd64, with:

* the work user `agent`, an ssh server (no host keys: the pod makes them at boot), `git`, `curl`, `xz`, `tmux`;
* Node 24 at `/opt/node24` and on the default PATH, Go, `jq`, `fd`, `rg`, `gitleaks`, `cistore`, `needs-you`;
* OpenCode in `/opt/agent-tools`, a folder the work user owns, so `npm install -g <package>@<version>` updates it without root. Of the programs OpenCode's package brings, the image keeps the one `opencode` runs;
* Playwright's driver, Chromium and WebKit with their system libraries, at the Playwright version of `browsertest/go.mod`;
* `install-claude-code` (below). It holds no Claude Code.

The base holds no Python: a product that needs it installs it.

The versions are those of `internal/devpod/pins/pins.toml` and the `go.mod` files; inside the image `/opt/pod-image/versions.env` lists them. Apt's lists stay, so a set-up can `apt-get install` without an update.

A login by ssh sees no Dockerfile `ENV`, so everything it needs is a link or a file. The driver and the browsers are linked at Playwright's default places in the homes of `root` and `agent`; `PLAYWRIGHT_DRIVER_PATH` and `PLAYWRIGHT_BROWSERS_PATH` are set for a GitHub container job, whose home is elsewhere. A product on another Playwright version installs its own browsers; the system libraries still serve. Each harness's own updater is off: Claude Code's by `/etc/claude-code/managed-settings.json`, OpenCode's by its config in the work user's home.

The Factory's form adds a filled Go module cache in `/opt/gomodcache`, writable by the work user and named in `$GOROOT/go.env`. What it lacks, Go downloads as usual.

## Build a product's image on the base

```dockerfile
FROM ghcr.io/efi0ng/fomo-pod:<hash>
RUN apt-get install -y --no-install-recommends ffmpeg
```

Install as root; leave the work user's home and `/opt/agent-tools` holding nothing that is root's. Keep no npm cache and no ssh host key in any layer: remove a key in the same `RUN` that makes it.

## A private image with Claude Code

`install-claude-code` installs the version the image pins, or the one given as its argument, as the work user into `/opt/agent-tools`; it fails with its reason. Add it as the last layer:

```dockerfile
FROM ghcr.io/efi0ng/fomo-pod:<hash>
RUN install-claude-code
```

**Keep that image private.** Claude Code's licence gives no right to redistribute it, so no published image holds it; a private image is for its builder's own use. A project can also run `install-claude-code` in its set-up instead, on a pod or a container of the public base.

## Tests and the workflow

`smoke.sh` runs in the built image with the network off, in a login by ssh:

```
docker run --rm --network none <base> bash /opt/pod-image/smoke.sh
docker run --rm --network none -v "$PWD:/src:ro" <factory> bash /opt/pod-image/smoke.sh /src
```

The `Pod image` workflow (`.github/workflows/pod-image.yml`) runs on a push that changes an input, by hand, and from `check` on a pull request that changes one. For each target it checks that the image holds no Python interpreter or `pip` anywhere and one OpenCode program. A tag the registry holds gets only that check. Else the workflow builds from a context that holds only the inputs (`podimage context`), runs `smoke.sh` and that check, refuses the image when any layer holds Claude Code, an ssh host key or an npm cache (`podimage layers`), runs the review's commands in a new Factory image, and pushes. An unclear answer from the registry stops the push. A pull request from a fork builds and checks and pushes nothing.
