---
paths:
  - internal/brokerconf/box.go
  - internal/cibox/boxsettings.go
  - internal/cibox/productbox.go
  - internal/cibox/setup/product.go
  - internal/cibox/start/logins.go
  - internal/cibox/start/product.go
  - internal/cibox/start/products.go
  - internal/cibox/start/refresh.go
  - internal/cibox/update
  - internal/jobs/box.go
  - internal/landing/boxjob
  - internal/landing/daemon/boxjobs.go
  - internal/landing/daemon/boxscheduled.go
  - internal/landing/daemon/boxslot.go
  - internal/landing/jobstore.go
  - internal/landing/productclone.go
  - internal/landing/productenv.go
  - cmd/landing/boxscheduled.go
  - cmd/landing/productbox.go
  - cmd/landing/productboxes.go
---
# central Droplet and product box

## What it is
How the two kinds of box of a box file ([ci-box](ci-box.md)) work together.

* **Central Droplet:** the [landing daemon](landing-daemon.md) keeps every product's queue (gates, statuses, comments, branch updates, merges, releases, schedules, the [map caretaker](map-caretaker.md), the review desk) beside the pool, broker, log store, pages and needs-you. It starts and reads each product box's jobs over the broker.
* **Product box**, one for each product: a [job service](job-runner.md) whose jobs run that product's code from its clone: the pull request test (scope, `before_pod`, `prose_only`, `pod_check`), the full suite and the `[[daemon.check]]` checks. The job leases its pod from the central pool. No daemon, broker, pool or log store of its own.
* **What it holds:** the product's read-only deploy key, its own broker logins, the pool's address and pods' key; it reads and writes a run's log-store folder with that run's token ([cistore](cistore.md)).
* A product's box may share the Factory's logins (owner, 2026-12-30).
* **What the Factory puts on every one and relies on:** the user `factory`, which its jobs and timers run as (and the `[landing] scope_user` where named); the job service; the box's broker logins and the central broker's address, by the server's tailnet name (the address also in `/etc/efiongs-fomo/product-box.toml`); the health reading each minute (`factory-memory`, sent with the driver login); the self-update (`factory-update`: every 20 minutes, first 5 minutes after boot) and the job `box-update-<box>`, which only starts it; a plain trial has neither. As root, `factory` may start the provisioning service and, except on a plain trial, the self-update.
* **Off:** a product box with no Droplet is off; nothing records it. Its tests and the project's scheduled runs wait; a suite's or check's saved filing goes on. Reviews a session asks for, releases and merges of already-passed pull requests go on.
* **Its `settings.env`** holds only what its jobs read, the names its `factory.toml`'s `[landing] spend_key` and `ready_key` give, where the box file lists them (and never a secret's): `start --product` sends this computer's values when it builds the box, `settings set --product P` changes one, under the product's own spend ceiling at its target's tip.
* **A request** is the arguments of the job's start; the box sends stage words and the end as messages; the test's record (a scheduled job's answer) is in the run's own log-store folder, which the daemon reads with the bucket key; a test's or a suite's record it copies to the product's place (`internal/landing/boxjob`). A scheduled run is not settled on a reply for another job, nor before its suite's record is copied: both are asked again on the next pass.
* **A check's answer** is `scheduled-checks/<name>/job.json` below the box's home. The folder is cleared at each run and its name is the product's, so it is apart from the Factory's own folders.
* **A full run's request** is the suite job with the commit as one more argument; the daemon keeps its record as a suite's and reads nothing of it as a pass before its own clone agrees on the tree ([landing daemon](landing-daemon.md)).
* **Its settings file** (in the product's repository, named by the box file): `[services] provision_script`, and optional `[droplet]` `size`, `image`, `swap_gb` and `[limits]` `test_seconds`, `suite_seconds`, `check_seconds`; any other key is refused. From the product's `factory.toml` it takes `[landing]`, `[plan] base` and the check names.
* **Provisioning** (at a build, at a refresh that changes the box, and at each self-update): the product's script runs as root in the clone with `--target BRANCH` (`--trial` on a plain trial), then the Factory's set-up.
* **A trial product box** holds the clone's tree and no key, so it runs no job; with `--serve`, beside a serving trial central Droplet, it is a live one under a trial's name ([ci-box](ci-box.md)).

## Runs on
Both boxes are Linux. `ci-box start --product P` makes a product box, after the central Droplet is up.

## Used by
The landing daemon, for every project: each entry names a `box`.

## Touches
The central broker ([pod-pool](pod-pool.md) `broker-config` gives each box an account of its own), [cistore](cistore.md), the pool, the product's repository over ssh.

## Gotchas
* A test waits, and is no failure, when the box runs another Factory release, another job holds the clone at another commit or alone (a full run), or the box does not answer: the pending status stays, no try is used, and it is asked again after 1, 2, then every 4 minutes. A closed, newly pushed or retargeted pull request ends the wait.
* For a box of another or older release, the daemon asks for the box's update and looks for its own release ([landing daemon](landing-daemon.md)). A box without the job refuses the ask, and its timer updates it. A release the box refused leaves the test waiting.
* A scheduled job the box cannot run is a `refused` run and its day is used; a box silent before the start uses no day.
* A silent box also holds the project's [map caretaker](map-caretaker.md), though its job runs beside the daemon ([landing daemon](landing-daemon.md)).
* A product's suite and checks are off until the central Droplet's settings give each a period; `status` names the setting. Its test needs none.
* Stage and end messages are lost on a daemon that is not listening: the job service's record and the log store are the truth.
* The logins are made only when the central Droplet starts: a product added to the box file later needs the central Droplet started again. A product box that stayed up then has old logins and an old broker address until `start --product P` gives it the new ones, with no rebuild, where its job service does not answer. A central live `start` does that itself for each product box of the box file once its Droplet is ready, and leaves one with no Droplet off ([ci-box](ci-box.md)).
* `stop --product` destroys the box's `settings.env`; the next `start --product` sends this computer's values, so a value set only on the box is lost.
* The clone moves only for a job and at a provisioning, so a change of the provisioning script waits for the next Factory release, or a start that builds or refreshes the box.
* A new `[[daemon.check]]` is refused until its product box is provisioned again.
* Provisioning stops the job service: a job started just after an update's last idle check is stopped, not waited for.
* On a fresh box the script runs before the job user exists; later the clone is that user's, and git run there as root refuses it.
* A product command's environment drops the settings that name a job's logins; the files stay readable to it.

## Avoid
* A command from a product's repository or copy run on the central Droplet, or a product's file read there as root.
* A GitHub write key, provider key or bucket key on a product box.
* Acting on a box's messages or records as trusted: a product's code runs there.

## Removed
None known.

## Quality
* **What matters most:** reliability first (a box that cannot run a job is waited for, never a failed pull request), then compatibility with a box of another release, maintainability, performance.
* **Invariants:**
  * No automatic path builds a product box; only an explicit start of that box does.
* **Evidence a change needs:** the request, message and record tests of both sides against fakes and a real nats-server (`internal/landing/boxjob`, `internal/landing/daemon`, `cmd/landing`, `internal/brokerconf`), and both boxes' set-up tests.
* **Only the owner checks:** a serving trial central Droplet with a serving trial product box.
