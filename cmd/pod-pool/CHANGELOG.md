# pod-pool changelog

## 0.23.0

- `broker-config` always makes each login as a key. The `--keys` flag is gone, and a config made with passwords cannot be rewritten for a changed list of computers.
- Every broker sign-in is with a key. A credentials file that holds only a password is refused, saying to run `ci-box computer set-up` on a computer.

## 0.22.0

- `broker-config --keys` writes a key in place of each password, its seed in the same credentials file. Every client reads either.

## 0.21.1

- Built with the module's new requirements (age and terminal input, for `ci-box computer`); nothing in what it does changes.

## 0.21.0

- `broker-config --computers F` gives each listed computer's keys the rights of the logins they stand for. The passwords stay.
- Signs in with a key where one lies beside the login file.

## 0.20.0

A `[[repository]]` of the pool file may set `registry_id`, the provider's registry credential for its `image`, so that image may be private. Its test, review and landing pods are then rented from RunPod only, and with no such provider the request is refused. A pod rented under another credential, or none, is not granted to it. With `registry_id` a landing has RunPod only, so leaving RunPod out (by setting, or after its failed starts) ends that landing's tries. Without the key nothing changes. A release from before this one refuses a box file or a pool file that holds the key: update `ci-box` (on this computer and the box), `monitor`, `pod-pool` and `landing` before it is set. To go back: remove the key, name an image that can be pulled without a login, and send the files again with the newer release before the older one starts.

## 0.19.0

* A `[[repository]]` of the pool file may set `cpu_ram_gb` with `cpu_flavours`: its CPU pods are rented from those flavours with at least that memory, and a pod rented with another number is not granted to it. A size no allowed flavour gives is answered by the repository's name and the GB. Older releases refuse a pool file with these keys: update before they are set. To go back: remove the keys, and remove the sized pods before the older `pod-pool` starts.

## 0.18.0

* A pool file may give a repository its own images in `[[repository]]` tables: `name` (`owner/name`), `image`, and optional `dev_image`, `dev_registry_id` and `review_cpu` (its reviews run on CPU pods, never a card). A request may name its repository, and the grant names it when the pod has that repository's image. Without a table every request gets the images it got before. An older pool refuses a file with a table: update the pool before the file holds one.
* A repository with a table has review pods of its own; repositories without one, and requests that name none, share the default pods. A waiting review with no free place removes the longest-idle review pod it cannot use (another repository, image, or a card pod for a CPU review).
* A pod goes only to a request for the image it was rented from, so after the default image changes an older pod is not granted.
* A `dev_image` without a `dev_registry_id` is rented with no credential, also when it is named as the default one.
* A malformed image reference in a repository table, or the box file's `pods.image` or `pods.dev_image`, is refused.
* A landing takes over a waiting pod, or a kept rental failure, only of its own repository.
* `pod-pool lease` takes `--repository owner/name`, and says when its pod has the pool's default image.

## 0.17.1

When the pool drops a pod that did not start, or did not answer, in time, the log line and the failed try in the pod's record give its location and the last status the provider reported, or say that they were not reported.

## 0.17.0

`broker-config` lets the central driver login and each product box's driver login send their own box's health reading to `cistore serve`. A central Droplet takes these rights when it is next started.

## 0.16.0

`pod-pool broker-config` takes `--product-box NAME`, repeatable: each named box gets a broker account of its own, with logins for its job service (`jobs.json`, which may also publish its jobs' stage words and ends), its self-update (`jobcaller.json`, `jobs.<box>.list` only), its pool calls (`agent.json`) and its log-store tokens (`driver.json`), written in `<out>/products/<NAME>/`. `jobcaller.json` of the central Droplet also reaches each box's job service and hears its stages and ends. Without the flag the config is unchanged.

A landing request may set `cpu`: the pool rents a new CPU pod for it, from a provider that rents CPU pods, in the landing's place and removed as any landing pod. With no `[cpu]` table, or when the request leaves out every provider that rents CPU pods, it rents a card pod instead and the grant's `cpu` is false. An earlier release refused such a request.

A CPU pod that is out of stock is refused as "no allowed CPU flavour is on offer", no longer as a card.

## 0.15.1

No change in what it does: it imports packages that gained the Factory host file's place and reader (`machinedir.HostFiles`, `agentconf.ReadHost`).

## 0.15.0

The default folders are the Factory's own, under one machine folder (`efiongs-fomo` in the local app data folder on Windows, in the user config folder elsewhere); an older folder is used while it exists and the new one does not. Downloaded programs start afresh in the Factory's cache folder. `AFT_CACHE` and every path setting still win.

## 0.14.3

Starts its programs through the Factory's command starter, so a program started by one with no console window opens none. Nothing else changes.

## 0.14.2

The suite's shared dependency list changed (the Monitor's window libraries were added), which gives every tool a new version number. What this tool does has not changed.

## 0.14.1

No change in what it does: it shares the job service and schedule packages, whose start now carries optional arguments.

## 0.14.0

A lease's `ran` (sent on `pods.release`) takes two optional fields: `issues`, at most 5 short lines (each one line, line breaks made spaces, cut to 200 characters; empty ones dropped) in the holder's own fixed words, and `spend_not_known`, a flag that the model spend was not read in full. The pool keeps them in the lease's listing and in the pod's record. The protocol version stays: an older holder leaves them out, and an older pool ignores them.

## 0.13.4

* A leased pod refused as busy is reported with its whole reading: host CPUs, load, free CPUs, workers and slowdown.

## 0.13.3

* A leased pod dropped at its ready limit is named with the last read that failed on its own, not with the read the limit cut off (`i/o timeout`).

## 0.13.2

The broker connection and the lease's clock now live in the shared client package (the `landing` tool uses them too); nothing changes in this tool.

## 0.13.1

A pod the pool starts with its own start script (RunPod, and Vast in `args` mode) now reaps its dead processes: the script ends with a bash loop that waits on a short `sleep` instead of `exec sleep infinity`, so an orphan that ends leaves no zombie in `/proc`. Pods started before the release keep the old script until they are removed.

## 0.13.0

`pods.request` takes `kind` "landing" (a pool that predates it refuses the request, which a lease reports as "no pod"), with the pull request in `origin.for` and the optional `max_price_per_hour`, `cards` (tried first) and `exclude_providers`. A landing is always given a newly rented pod, ahead of every waiting request (a rental still under way when a caller's round ends is given to the same pull request's next request; a pod nobody takes for a minute is removed); its pod is removed when released or when its lease lapses, never idled or granted again. The pool file takes an optional `[landing]` table: `reserve` (places only landings may take; a landing pod in one fills it, so it comes off the other pods' room only while empty, and always off the dev pods' limit) and `name_prefix` (a prefix that no other prefix begins or is begun by); the start-up check, `sweep` and `list --provider` cover it. Without the table a landing is still served, with a pod named by `prefix` and no place kept. A grant carries `card` and `running_since`; a pod's record has kind "landing" and a `for` field. The protocol version stays 1.

`pod-pool lease --config F --plan P --branch B --for PR --cap D --key-file F --report F [settings] -- COMMAND...` holds a landing's pod while COMMAND runs. It asks in rounds (the request's `--max-price`, repeated `--card` and `--exclude-provider` are the landing's terms), drops a pod whose host is too busy (`--reading-command` run on the pod, against `--min-free-cpus` and `--max-slowdown`), that the project's `--check` refuses or that is not fit within `--ready` of running (30 s to 15 m; a failed start), and runs COMMAND with `POD_ADDRESS`, `POD_PORT`, `POD_USER`, `POD_KEY_FILE` (the key's path), `POD_HOST_KEY`, `POD_NAME`, `POD_PROVIDER` and `POD_CARD` in its environment. The 5th failed start (`--max-failed-starts`) or `--renting` (15 m) in all ends the run; `--removed-before-use` (2) pods removed before use leave their provider out; `--cap` after a pod began to run removes it. The pod is released with removal when COMMAND ends, on an interrupt and at the cap. `--report` gets a JSON report (the pods with their provider, card, price, how each ended and cost, the failed starts, the total, how the run ended: done, cap, stopped or no pod); `--progress` gets one JSON line for each renting event. Exit status: 0 done, 1 COMMAND failed, 2 wrong command line, 3 cap, 4 stopped, 5 no pod, 6 the lease command itself failed (the pool cannot be reached, the key, config or progress file cannot be read, the report cannot be written; the report says `error` when it can be written). A pool that predates kind "landing" refuses the request, which ends the run as "no pod". A "no pod" answer for a rental the pool gave up now carries an optional `provider`: the provider whose pod failed; it names none when no allowed card was on offer (nothing was rented), which a lease waits out within `--renting` without counting a failed start. A landing request that leaves out every provider is refused at once, naming them.

## 0.12.2

The SSH client asks for the pinned host key's algorithm, so a server that holds several host keys (a Windows OpenSSH service holds three) is no longer refused as "changed"; a caller that takes no output no longer panics.

## 0.12.1

The shared pod `Record` gains an optional `usage` field (the pod's last usage message), omitted when empty; no change in behaviour for the pool.

## 0.12.0

`broker-config` now also exports the `models.login` service: the MONITOR account serves it to the AGENT account only (the owner's Monitor answers `review`'s request for the ChatGPT login), and an agent login may ask for it but not subscribe to it. No other login gets it. A lease's `ran` record (`pods.release`) takes an optional `route` ("subscription" or "paid") that an older pool ignores. Re-run `broker-config` and restart the broker to get the service; every earlier credentials file stops working, as always.

## 0.11.1

The error when Vast.ai makes an instance but returns no id now reads "no instance id from Vast.ai for the instance it made" (Go style: an error starts lowercase).

## 0.11.0

`broker-config` lets serve subscribe to cistore.job.*.progress (the progress relay of cistore serve). Regenerate and reload the broker configuration before turning `[serve] progress` on.

## 0.10.1

The Go module path is now github.com/efi0ng/efiongs-fomo and --version reports the suite as (efiongs-fomo <suite>), after the repository rename.

## 0.10.0

Every pod the pool rents leaves one record. With `POD_POOL_RECORDS` set to a folder, `pod-pool serve` writes a JSON file `<YYYYMMDD-HHMMSS ended UTC>-<pod>.json` there for each pod that ends (released, dropped, idle, at its cap, unclaimed, lease lapsed, not prepared, rental failed or gone), with its leases, costs, failed tries and the reason; the file is written by rename, off the request path, and holds no address, key or lease id. `pods.request` takes an optional `origin` (`by`, `machine`, `for`); `pods.release` takes optional `ran` (`result`, `harness`, `model`, `model_usd`) and `trial`. The protocol version stays 1, and a caller that sends none of these reads "unknown".

## 0.9.4

No change in what it does: it is rebuilt because the needs-you service package it includes changed (a dismissal of a question whose source is out of reach clears it at once).

## 0.9.3

No change in what it does: it is rebuilt because the needs-you service package it includes changed (a question line carries an `asked` field).

## 0.9.2

No change in what it does: it is rebuilt because the needs-you service package it includes changed (a question is named by a key, not its title; protocol version 2).

## 0.9.1

No change in what it does: it is rebuilt because the needs-you service package it includes changed (an answer whose question went is kept and shown as not delivered).

## 0.9.0

`broker-config` also writes the logins of the needs-you service (`needsyou.json`, for `needs-you serve`) and of the owner's computers (`owner.json`, one shared login: send a computer's list, read the merged list, answer, collect). Both are `auth_users` of the callout. The CI account exports the needs-you subjects: the owner's account gets the owner's and each computer's, the job account the pods'. Every other login keeps its rights. New passwords each run, as before.

## 0.8.0

`broker-config`: the monitor login may call `cistore.reports` beside `pods.list`, and `serve` may answer it and the jobs' `cistore.job.*.report` subjects. Regenerate the broker config and restart the broker; move the pin (the version the box runs) before a settings file that names the new `cistore` keys.

## 0.7.1

Nothing changes for this tool: it shares the pool client and SSH packages, which gained a `List` call and a pod wrapper.

## 0.7.0

The pool rents CPU pods and dev pods, on RunPod only. Two optional tables in the pool file: `[cpu]` (`max_price_per_hour`, `disk_gb`, `flavours`, `vcpus`, `ram_gb`) and `[dev]` (`name_prefix`, `keep_free`, `cap_hours`, `image`, `registry_id`). With neither table nothing changes. `name_prefix` and `prefix` must not begin one another, and `keep_free` must be above 0 and below `max_pods`. An older pool refuses a file with these tables (unknown key), so install this binary before adding them. No new key line starts with `prefix`, `max_pods`, `lease_minutes`, `idle_minutes` or `backstop_minutes`.

`pods.request` takes the optional `cpu` (a CPU pod, rented as `cpu: {id, vcpuCount}` in place of a card, with no CUDA condition, at or under the CPU ceiling) and `kind` `dev`. An idle pod goes only to a request for its sort. A dev request is answered "no pod" with `full` at once when dev pods are at `max_pods` less `keep_free`, or the pool is at `max_pods`; a caller asking again in rounds finds the pod it started. A dev pod uses `dev.image` with `dev.registry_id` as the request's `registry`. A dev lease first runs `lease_minutes`, like any lease; the holder's first `pods.renew` confirms it and extends it, and the pod's marker, to the cap (the rental start plus `cap_hours`), and any later renew answers the same expiry and changes nothing (a renew whose marker write fails is an error and leaves the lease unconfirmed). A lease nobody confirms ends at the first expiry and its pod is removed, also after a restart: a caller that has gone leaves no pod running to the cap. A client must send that one renew after the grant. A dev pod is removed by the service at the cap (and by its own watchdog one minute after its lease marker goes), is never granted to a second request, is skipped by the idle backstop, and is removed when released. A dev rental that fails, or is under way when the service stops, keeps a record marked for removal (saved, so a restart finds it), so a pod the provider made is removed and never recorded as a dev pod found running. Removing a pod by name removes every pod of that name. A pool that predates the request fields grants a pod with a card to a dev or CPU request: a grant now carries `kind` and `cpu`, so a caller can check it got what it asked for.

`pods.release` takes `pod` (a dev pod's name) in place of `lease`: the pod is removed; any other name is refused. A reply to a failed removal says the pool tries again at the provider's next list. No new subject: the broker logins are unchanged.

`pods.list` gains `kind`, `address`, `port`, `user` and `host_key` on a dev pod (protocol stays 1). At every list of a provider that answers, a dev pod it lists with no record is recorded (address and price from the provider, its rental time from the provider), left running and listed, never granted; it is removed at the cap. `pod-pool sweep` never removes a dev pod; `list --provider` shows them with a third column `dev`.

## 0.6.0

The pool goes on when a provider's list fails. A provider is down after two failed lists in a row, or a failed first list: the pool rents nothing from it, grants none of its idle pods and removes none of its pods, keeps its leased pods and records, and asks it again after 15, 30, 60, then every 120 s. Each list and each removal gets 10 s, and a provider answer cut off at that deadline now counts as a failure (before, a cut-off body read as an empty answer). With no provider answering, `serve` still starts and a request is refused "no pod" naming each. Every list that answers also removes the pool's pods that have no record, and a pod whose removal failed stays marked (kept across a restart), is never granted and is removed at the next answer.

`pods.list` gains the optional `failed_providers` (protocol stays 1), and `pod-pool list` prints each under the table. `pod-pool list --provider` prints every provider that answers, then fails naming those that did not.

## 0.5.2

No behaviour change of its own: it imports the job service package, whose `stop` now also stops a job left running by an earlier run of the service.

## 0.5.1

The reply to a request refused at once because the pool is full (`refuse_if_full`) carries `"full": true` next to `no_pod` (an optional field; protocol version stays 1). The "no pod within N s" answer of a request that waited does not. A consumer needs this tool and `review` released together: `review` with `refuse_if_full` now treats a "no pod" as final at once only when it carries `full`.

## 0.5.0

`broker-config` also writes the logins of the job service (`job-runner`): `jobs.json` for `job-runner serve`, in the account `CI` and allowed only its own bucket `jobs` and the four `jobs.` services; and `jobcaller.json` for the callers, in a new account `JOBCALLER` that imports only those four services. The agents' and the monitor's accounts get no `jobs.` subject, and the pool's, agents' and monitor's rights are unchanged. Every login's password is new on each run, as before: run `broker-config` and restart the broker and every service that uses a login.

`pods.request` takes an optional field `refuse_if_full` (the protocol version stays 1): when no pod is idle or being rented and `max_pods` is reached, the pool answers "no pod" at once, renting nothing and queueing nothing. An idle pod is still granted, and below `max_pods` the pool rents and waits as before. A pool that predates the field ignores it and waits.

## 0.4.1

Pods on Vast.ai are listed again: Vast.ai refuses its old list address (410 since 2026-12-07), so `sweep`, `list --provider`, the wait for a rented pod to start and the pool's own removal of idle pods all failed there. The list is now read from `/api/v1/instances/`, every page of it. No other call changed. Install the new binary and restart the pool.

## 0.4.0

`pods.release` takes an optional `remove`: the pod is removed through its provider instead of going idle, and leaves the pool before any waiting request can be granted it. The protocol version stays at 1 (an older pool ignores the field and idles the pod). `review` uses it when it stops a silent job.

## 0.3.0

`broker-config` also writes the settings for cistore's job broker: an account `CISTORE_JOBS`, a `serve` login (`serve.json`) and a `driver` login (`driver.json`) with their rights, and an auth callout whose issuer key it writes to `cistore-issuer.seed` (a new key each run, like the passwords). Every existing login (`pool`, `agent`, `monitor`) is an auth user of the callout: it keeps its rights and never goes through it. Run it again, restart the broker and give the pool its new `pool.json`; until `cistore serve` answers, a connection with an unknown login is refused after the callout times out.
The broker config gives `serve` the subject `cistore.lookup` and the driver the right to ask it; re-run `broker-config` and restart the broker.

No change in what `pod-pool` does beyond its existing change. It is rebuilt because the suite gained a dependency (tailscale.com, for cistore's client mode).

## 0.2.0

A `[[rental.providers]]` entry for "vast" takes an optional `launch_mode`: "ssh_direc" (the default; the create request is unchanged) or "args", which rents in entrypoint mode (the boot script as the image entrypoint's arguments, port 22 mapped, the pool's own sshd, as on RunPod). The start script now runs apt-get only for what the image lacks (sshd, curl), so an image that holds them boots with no download. An older pod-pool refuses a file with `launch_mode` ("unknown key"), so move the pin before adding it.

## 0.1.0

First release: `pod-pool` leases rented pods one holder at a time over NATS. `serve --config F` connects to a JetStream broker, owns a key-value bucket of pods and leases and answers `pods.request` (waits until a pod is granted or the wait limit passes), `pods.renew`, `pods.mine`, `pods.release` and `pods.list`; `list [--json]` prints the pods; `broker-config --config F --out DIR` writes a nats-server config with three accounts (the pool, agents, a read-only monitor) and their logins. It rents on RunPod (Secure Cloud) and Vast.ai with its own clients: the cheapest allowed card at or under `max_price_per_hour`, named with the config's prefix, and it removes only pods with that prefix. It reaches its pods over SSH in pure Go (a pod's host key is taken on first contact and a changed one is refused) and puts on each a watchdog that removes the pod, with the pod's own credentials, after `idle_minutes` without a lease and at `cap_hours` whatever else happens. `list --provider` reads the providers directly (no broker) and `sweep` removes every pod with the prefix through them. Every limit, name and provider key variable comes from the project's config file (`[rental]`); the file holds no key.
