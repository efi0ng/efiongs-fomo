---
paths:
  - images/pod
  - internal/podimage
  - .github/workflows/pod-image.yml
  - .github/scripts/pod-image.sh
  - .github/scripts/pod-image-review.sh
  - .github/scripts/pod-image-review-run.sh
---
# Pod image

## What it is
The Factory's public image for its pods, `ghcr.io/efi0ng/fomo-pod`, in two forms from one Dockerfile (`images/pod/README.md`: what each holds, how to build on the base).

* `base`: what a pod's boot, guard, launcher and review need, with OpenCode and Playwright's browsers. It names no project; products build on it.
* `factory`: the base plus the Go libraries the Factory's code uses, in `/opt/gomodcache`.
* `install-claude-code`: adds Claude Code in a private image or a project's set-up. Until it has run, `/usr/local/bin/claude` is a link to nothing.
* `smoke.sh`: each form's test, run with the network off, in a login by ssh. Products run it in their own images too.
* `internal/podimage`: a tag (a hash of the form's inputs), the build context, the registry's answer, the layer check and which changes start the workflow.
* The `Pod image` workflow builds, tests, checks and pushes, and runs [review](review.md)'s commands in the Factory's form, in a new image before its push. A tag the registry holds is not built again, only held to the workflow's own Python and OpenCode checks.

## Runs on
GitHub Actions; the image on a rented pod ([pod-pool](pod-pool.md)) or a container, Linux amd64.

## Used by
The `browser` job ([monitor page tests](monitor-page-tests.md)), `review.toml` ([review](review.md)), [dev-pod](dev-pod.md), and the images a pool file or box file names.

## Touches
The GitHub container registry, the downloads pinned in `internal/devpod/pins/pins.toml`, the npm registry, the Go module proxy and Playwright's download hosts.

## Gotchas
* The package is public: a push to any branch that changes an input publishes a new public image.
* Accepted: the registry has no conditional push, so only the workflow's queue (100 waiting, then canceled) keeps two runs from pushing one tag.
* The harness's update in [dev-pod](dev-pod.md) and `npm install -g` work because `/opt/agent-tools` is the work user's; an update of OpenCode there brings back the spare programs the image drops.
* The image keeps only OpenCode's AVX2 build: on a processor without AVX2 it does not run, and a review downloads OpenCode.
* Each harness's own updating is turned off by a file, not a Dockerfile `ENV`, which neither a login nor a command run over ssh sees.
* A product's image must hold no ssh host key in any layer: remove one in the same `RUN` that makes it.

## Avoid
* Publishing an image that holds Claude Code: its licence gives no right to redistribute it.
* A project's name, or a private image or registry id, in the recipe or the workflow.

## Removed
`images/agent` (a recipe adding Claude Code and OpenCode to a given base, which nothing here built): `images/pod`. PI (with `pi-subagents`) and the second Node it ran on. Python (with `pip` and `venv`) is no longer in the base: a product that needs it installs it.

## Quality
* **Invariants:** None known.
* **Evidence a change needs:** a green `Pod image` run on the branch.
