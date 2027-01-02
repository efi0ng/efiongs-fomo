---
paths:
  - cmd/pod-pool
  - internal/pool
  - internal/provider
  - internal/watchdog
  - internal/podssh
  - internal/brokerconf
  - internal/brokerlogin
  - internal/computers
  - internal/lease
---
# pod-pool

## What it is
The service that rents pods from GPU/CPU providers, leases each to one holder at a time over NATS and keeps every pod's cost. One program, `cmd/pod-pool`, with a project's TOML file (`--config`; every limit is the project's, none has a default, unknown keys are refused).

* `serve`: the pool service (`internal/pool`). The only writer of its JetStream bucket `pool`; callers use the subjects `pods.request`, `pods.renew`, `pods.mine`, `pods.release` and `pods.list`, all carrying `ProtocolVersion` (`protocol.go`). A release may carry `ran` (what the holder ran and its model cost) with optional `issues` and `spend_not_known`: at most five issues of 200 characters each (line breaks become spaces), in the tool's own fixed words, cut by the pool and kept in the pod's record; an older holder leaves them out and an older pool ignores them.
* Repository images (`internal/pool/repository.go`): the pool file's optional `[[repository]]` gives a repository `image`, `registry_id`, `dev_image`, `dev_registry_id` and `review_cpu` (its reviews run on CPU pods). A request names its `repository`, never an image; a grant names it back when the pod has its image, else the caller warns. A repository's dev image never gets the default one's registry credential, even under the default image's name. `registry_id` is `image`'s credential, chosen by the pool file only: such a pod is rented from RunPod alone (`Rents`; with no such provider the request is refused), and an idle pod or a landing takeover needs the same image and credential. With `registry_id` a landing has RunPod only, so leaving RunPod out (by setting, or after its failed starts) ends that landing's tries.
* A repository's CPU size: `cpu_ram_gb` with `cpu_flavours` (both or neither, and only with `[cpu]`) rent its CPU pods (reviews', landings' and dev pods') with at least that memory (as `ram_gb` is the least) from those flavours; the vCPUs, disk and price cap stay `[cpu]`'s. A pool file without them has neither key.
* `list [--json]`: the service's pods, as monitors read them (each with its kind and its ended leases); `list --provider` reads the providers directly, no broker.
* `lease [flags] -- COMMAND...` (`cmd/pod-pool/lease.go`, `internal/lease`): holds one landing pod for a project's command (`--repository owner/name` picks its image). It asks in rounds, checks the pod is fit (the host's reading, then the project's check), runs COMMAND with the pod's address and key path in its environment, renews the lease, releases it with removal at the end and writes a JSON report. A pod not fit at its ready limit is named with the last read that failed on its own, not the read the limit cut off; a host refused as busy is named with its whole reading (host CPUs, load, free CPUs, workers, slowdown).
* `sweep`: removes every pod with the pool's name prefix (and the landing prefix) through the providers, for when the service is not there.
* `broker-config --out DIR [--product-box NAME]... [--computers F]`: writes the nats-server config and a login for each role: pool, agent, monitor, `cistore serve`, driver, job service, job caller, needs-you service, the owner and the auth callout's issuer seed (`internal/brokerconf`); each [product box](product-box.md) gets an account of its own with a job service, job caller, agent and driver login. Each box's driver login may send its health reading to `cistore serve` ([cistore](cistore.md)); a product box's goes on a subject exported to its account alone. It is the one place the broker's accounts and their rights are defined for every service of the suite. The MONITOR account also exports `models.login` (the owner's ChatGPT login, `internal/modellogin`) to AGENT and each product box's account only, and agent users may not subscribe to it.
* Computers' keys (`internal/computers`): `computers.toml` beside the box file names each computer's public keys, one for each of the agent, monitor, owner and driver logins and one ssh key. A broker key has its login's account and permissions; the logins the broker was made with still work beside it. A running box takes a changed list without new logins ([ci-box](ci-box.md) `box push`). The pool keeps every ssh key no list put there.
* Logins are keys: each credentials file holds its user name and the key's `seed`, the config its public key, with a `# login <user> <public>` line each, which a rewrite for a changed list reads. `idle.json` is [ci-box](ci-box.md)'s own set-up's login (`pods.list` only).
* Signing in (`internal/brokerlogin`): every sign-in with a login goes through it, with a key: a computer's own beside the credentials file (`agent.json`, `agent.nk`), else the file's `seed`. A file with neither is refused, saying to run `ci-box computer set-up`. A connection whose key the broker stops taking is closed, so its holder dials anew. An ssh key to pods is likewise the computer's own `computer_ssh_key` beside the named file, else the named file (`computers.PodKey`): the server's daemon user and product boxes have no key of their own.
* Providers (`internal/provider`): `runpod` (Secure Cloud) and `vast`, tried in the file's order; each rents the cheapest allowed card within `max_price_per_hour`, waits until the pod answers over SSH, takes its host key and puts the watchdog on it. Only agents' public SSH keys and the watchdog go on a pod from the pool.
* `internal/watchdog`: the shell script the pool installs on each pod. One process ends an idle pod, another ends it at the age cap, so a dead idle loop still ends at the cap.
* `internal/podssh`: the suite's SSH in pure Go (a pod's host key is taken on first contact and any change is refused). Also used by `dev-pod`, `review` and `internal/devpod`.
* Kinds: review pods (`prefix`), CPU pods (`[cpu]`), dev pods (`[dev]`, with their own `name_prefix`; a dev request is refused without the table) and landing pods (`internal/pool/landing.go`; optional `[landing]` with `reserve` and `name_prefix`).

## Runs on
`serve` on the CI box beside the nats-server that `broker-config` configures. `list` and `sweep` on any machine with the provider keys (`sweep` and `list --provider` need no SSH key).

## Used by
`review` and `dev-pod` request and release leases through `internal/pool/client` and `internal/pool/rounds`. `pod-pool lease` asks for landing pods the same way. The broker connection (`client.ConnectConfig`), the lease's pool (`client.LeasePool`) and its clock (`client.RealClock`) are there for `pod-pool` and [landing](landing.md) alike. Monitors call `pods.list`; [ci-box](ci-box.md)'s `start` runs `broker-config` once, its `status` and `stop` list the pool through `internal/pool/client` (no copy of `pod-pool` on the computer), and its `stop` runs the pinned `sweep`. The broker's logins are made by `internal/brokerconf`; `cistore`, `dev-pod`, `job-runner`, `needs-you`, the [Monitor](monitor.md) and `ci-box` sign in with them.

## Touches
The providers' REST APIs (keys read from the variable each provider names in `key_env`, never from the file), the broker, each rented pod over SSH, and with `POD_POOL_RECORDS` set a folder that gets one record file for each pod that ends and each failed rental, which may hold the pod's last usage message in `usage` ([cistore](cistore.md) stores them).

## Gotchas
* Every state change is written to the bucket before the pool's lock is let go, so a restart finds what was held; provider calls are made outside the lock.
* A pod is removed by its own watchdog first; the service removes an idle pod only after the extra `backstop_minutes`. A recorded pod its provider no longer lists is forgotten, and a listed pod with the pool's prefix and no record (or a ready record held by another provider), and a listed pod marked for removal, are removed (`reconcile`, every 15 s). A pod gone from its provider ends at its last listing (saved at most once a minute).
* A provider whose list fails twice in a row (or fails before ever answering) is not used and shows in `pods.list` as failed; it is asked again after a growing pause. Its leased pods and records stay and count toward `max_pods`, so they hold up requests until it answers (accepted); a cut-off or empty answer is an error, never "no pods", though a valid JSON answer without its `pods` field still reads as none (known gap). A pod whose removal failed keeps a saved mark and is removed at the next answering list; it is never leased again.
* A pod dropped because it did not start, or did not answer, in time leaves its location and last status in the log and in the failed try of its record, as the provider gave them while the pool waited for it to run: nothing is asked at the drop. A pod that ran and never answered therefore shows the status it had when it began to run.
* A caller that waits for a pod must ask in rounds (`internal/pool/rounds`): the broker refuses a reply later than its export's 2-minute window.
* `broker-config` makes new keys each run: every earlier one stops working. A computer's key still signs in where `--computers` lists it.
* A dev lease is not renewed like a review lease: its first renew confirms it and extends it to the cap. A dev lease nobody confirms ends and its pod is removed. `sweep` never removes dev pods. A dev pod goes at its cap or when released by name, never for idling by the pool (the guard on the pod does that).

* No pod prefix begins with another kind's prefix, so a sweep by one never reaches another's pods.
* A lease id is the only credential: the pool keys leases by its hash and no listing shows it.
* A landing request needs `origin.for`. With `cpu` it gets a CPU pod; with no `[cpu]` table, or every provider that rents CPU pods left out, a card pod, and the grant's `cpu` says which. A lease whose CPU request an older pool refuses asks again for a card pod and says so. It always gets a newly rented pod, ahead of every other waiter, never idle-granted; the pod is removed at release, lease lapse, give-up and, when no request has taken it for a minute (or after a restart), as unclaimed. A request whose round ended while its rental was under way finds that rental again: the next request of the same repository, `origin.for`, image and pod kind takes over the pod, never one granted before; a failure of a rental whose request had gone is told to that next request. The pod is saved (kind, `for`, pending) before the provider is called, so a restart removes it as a landing pod. With no `[landing]` table it carries the pool's prefix and no place is kept.
* `reserve` places are for landings only: reviews and dev pods rent only while the total stays under `max_pods` less the reserve not yet filled by landing pods (a landing pod in a reserved place fills it; counted once), and the dev limit is `max_pods - keep_free - reserve`. A waiting landing request with no pod and no free place removes the longest-idle review pod (reason `made room`) once, not while a removal or its own rental is under way. A landing request that leaves out every provider is refused at once, naming them.
* A landing's ceiling is the lower of the project's cap and the request's; preferred cards are tried first, then price; `exclude_providers` are skipped in the pool and refused by the rental plan.
* A grant carries `card` and `running_since` (when the provider reported the pod running, before the wait for it to be reachable; the lease's ready limit and cap count from it); a landing's record has kind `landing` and `for`. `reconcile`, the provider's `ours`, `sweep` and `list --provider` cover the landing prefix.
* The lease treats only a `no pod` reply that names a `provider` (the one whose pod failed) as a rental the pool gave up (a failed start); a plain `no pod`, also "no allowed card is on offer", or "no allowed CPU flavour is on offer" for a CPU pod (the provider's `ErrNoStock`: nothing rented, no record), is a `waiting` progress line and is asked again in rounds within the renting limit. A pool that predates kind `landing` refuses it, which ends the run as `no pod`.
* Every lease asks as a landing, so a lease for a scheduled suite uses a landing's reserved place the same way, and a landing may wait behind it.
* A repository with a `[[repository]]` table has review pods of its own (idle, renting and saved); those without one, and requests naming none, share the default pods. A waiting review with no free place removes the longest-idle review pod it cannot use: another repository's or image's, or card against CPU (`made room`).
* A pod keeps the image and credential it was rented with, so after the default image changes it is not granted; an older pool's record, which has none, reads as the current default.
* A pod also keeps the `cpu_ram_gb` it was rented with: after that number changes it is neither granted nor taken over by a landing, and goes as idle or unclaimed (a change of the flavour list alone keeps it). A record without one is of `[cpu]`'s size.
* Going back to a release without the keys: remove them, and remove the sized pods before the older `pod-pool` starts, since it does not know a saved pod's size.
* Only the provider's catalogue knows a flavour's memory: a repository's own size that no allowed flavour of any provider asked gives is `ErrNoSize`, an `ErrNoStock` (nothing rented, no failed start, no dev place held). The reply names the repository and the GB, and the caller asks again within its renting limit; it never gets a smaller CPU pod.
* The lease prints neither the lease id nor key content; COMMAND gets the key's path. At the cap and after the stop grace the lease kills COMMAND only, not its children, after releasing the pod.
* Lease exit codes: 0 done, 1 done but COMMAND failed, 2 usage, 3 cap, 4 stopped, 5 no pod, 6 the lease's own failure (pool, key, config, progress file or report; the report ends `error` when it can be written). A refused renewal ends as stopped. A hard-killed lease is left to lease lapse.
* Where the pool's start script is the container's first process (RunPod, and Vast in `args` mode), every orphan on the pod becomes its child: it ends in a bash loop that waits on a short `sleep` and so reaps them. `exec sleep infinity` reaped none, and the zombies failed tests that wait for a process to go (FOMO-189).
* Only RunPod rents CPU pods (reviews' and landings') and dev pods; a provider without that API is skipped for them.
* Vast.ai refuses ssh connections for a while after it reports running (exit 255, then not set up, then ready): the first refusals are no verdict, and the ready limit counts from running. A failed Vast.ai removal leaves a stopped machine that still bills: check the provider's list after a run.
* `podssh` asks the server for the pinned key's algorithm (RSA: SHA-2 forms), because a server with several host keys shows the client's preferred one, not the pinned one.

* A broker that accepts anyone sends nothing to sign, so it can never take a key. A refused sign-in can read as a timeout while nothing answers the auth callout.

## Avoid
* A provider key, a private key or a token in the config file: keys come from the environment variable named by `key_env`.
* Calling a provider while holding the pool's lock.
* An image, registry id or CPU size taken from a request: only the pool file chooses them, since a [product box](product-box.md) is not trusted.
* A secret through the broker or the service: model and deploy keys go from the session over SSH.
* A cross-account JetStream watch: only the CI account has JetStream, and a watch needs broad delivery grants.

## Removed
Password logins to the broker: every standing login is a key.

## Quality
* Only the MONITOR account serves `models.login`, and only AGENT imports it (FOMO-116).
