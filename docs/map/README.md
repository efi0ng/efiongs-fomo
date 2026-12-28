# System map

One card per mechanism this repository owns, each listing the files it describes (`paths`). `map-check` checks the format and, at a pull request, that a change under a card's paths comes with its card.

## Tools

* [map-check](map-check.md): checks a project's map, couples changes to cards, judges commit messages and invariant decisions.
* [map-caretaker](map-caretaker.md): the daily pass over one card and its invariants, judged with no model, and its box job.
* [plan](plan.md): makes a plan's worktree and submits its plan for any project, from its `factory.toml`.
* [fomo](fomo.md): the launcher: runs the Factory's tools at the suite a project pins, and moves the pin.
* [linear](linear.md): the Linear client: reads and writes issues, projects and milestones through the GraphQL API.
* [pages](pages.md): the pages client: publishes agent pages to a project's pages repository and prints their links.
* [fomo-agents](fomo-agents.md): places the workflow package into a project's `.fomo/` and starts a harness on it.
* [hooks](hooks.md): the git hooks the Factory places in any project's clone: its scans, the project's steps and the placing of the Factory's files.
* [factory folders](factory-folders.md): the Factory's machine folder on every system, and the one lookup of its settings and secrets.
* [pod-pool](pod-pool.md): rents pods and leases them one holder at a time; writes the broker's config and logins.
* [landing](landing.md): tests a pull request, or the whole suite of a branch, on a leased pod and reports the result.
* [landing daemon](landing-daemon.md): decides which pull request is tested next, settles merges, makes releases and updates itself.
* [review](review.md): a code review of a branch on a leased pod.
* [dev-pod](dev-pod.md): brings up, lists and drops a pod for one agent session, with its idle guard.
* [job-runner](job-runner.md): runs a project's long jobs as child processes and keeps their state.
* [needs-you](needs-you.md): one list of what waits on the owner, and the answers carried back.
* [model-use](model-use.md): what the model harnesses on a machine have spent: pod status, accounts' sessions, tokens and dollars by model.
* [pod-login](pod-login.md): the receiver on a target that writes a pushed ChatGPT login for OpenCode.
* [cistore](cistore.md): the CI bucket and job broker: uploads, job tokens, reports.
* [ci-box](ci-box.md): builds, sets up, stops and checks a box file's central Droplet and product boxes.
* [central Droplet and product box](product-box.md): how the queue on one box runs a product's jobs on another.
* [pod-check](pod-check.md): a host load reading.
* [pm-check](pm-check.md): the PM's check, one read-only reading of sessions, pull requests, branches, pods and Linear lists.
* [quality](quality.md): the quality figures of a project's landings and its quality report, from the project's settings.
* [monitor](monitor.md): the Factory Monitor window: costs, merges, pods and the buttons that run the Factory's commands, for every listed project.
* [program starts](program-starts.md): the one starter that hides console windows on Windows, the rule that refuses any other start and its released tool `go-starts`.
* [monitor page tests](monitor-page-tests.md): the Monitor's page drawn in Chromium and WebKit, the Go-made models it is drawn from and the `browser` job.

## Build and release

* [pod-image](pod-image.md): the public image for the Factory's pods, and the workflow that pushes it.
* [release](release.md): change files, the change check, the release workflow and what a new tool needs, `factory.toml` reading included.
* [commit-hooks](commit-hooks.md): what keeps secrets and private terms out of this repository: its hook settings, the denylist and the workflows' scans.

## Standing rules

* [quality-profile](quality-profile.md): the owner's ranking, the checks and what only the owner checks.
* [principles](principles.md): the owner's nine standing principles.
