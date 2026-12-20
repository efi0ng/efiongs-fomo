# pm-check

The PM's check: one read-only command that reads what a project manager watches and prints the lines worth acting on. It runs on Windows, Mac and Linux: `fomo pm-check`.

```
pm-check
pm-check --version
pm-check --help
```

It takes no other options. What it watches is in one file, `~/.config/efiongs-fomo/pm/pm.toml` in the user's home folder on every system (not the system's configuration folder):

```toml
# The checkout whose Linear login is used (its .env, and the files that .env names). Needed.
login_from = "~/src/widgets"
# The folders of the products' checkouts. Needed.
products = ["~/src/widgets", "~/src/gadgets"]
# The Needs you list's own settings file. Optional: without it the list is not read.
needs_you = "~/.config/needs-you/computer.toml"
```

`~` and either slash work in a path; a relative path is refused, and so is a key not listed here. Beside it, `page.md` (where things stand) and `notes.md` are the PM's own files; the check only measures them. A missing or unusable `pm.toml` prints the reason, the file's full path and an example on stderr, prints no part, and exits 2.

From each product's `factory.toml` it reads `linear_team`, `linear_label` (optional), `[plan] base` and whether there is a `[dev_pod]` table, and nothing else of the file; `owner/name` comes from `git remote get-url origin`. A product whose folder or `factory.toml` cannot be read prints its folder and a `FAILED` line, and the others go on. A missing key fails only the parts that need it, by its name.

## Output

Stdout holds only the parts, in this order, each a `== heading` and its lines; a part with no lines is left out, and a check with nothing in it says `nothing to report`. No progress, timing, colour, padding, blank line or summary; stderr is empty unless the exit is 2. A part that could not be read is its heading and one line, `FAILED: <program>: <the last line of its error>`, cut at 200 characters, so an empty part always means it was read and is empty.

* `== sessions`: `<address> <status> t<turn> <tab> pm=<label>` for each terminal of the caller's Herdr space (the space is found from `HC_TERMINAL_ID`), then each session labelled `pm=steer` elsewhere with its full `where`, then `<machine>: <state>` for each machine that is not connected. Outside Herdr: `not in a Herdr terminal`.
* `== needs you`, when `needs_you` is set: `<agent_key> <title>` for each question, with `answered` or `answer failed: <reason>`; `<agent_key> answer lost: <reason>`; `<source> last seen <n> min ago` for a computer, or a source that holds something, that is out of reach. An offline list is `FAILED` above the last questions it kept.
* `== pods <owner/name>`: `<name> <plan> <age> $<cost> <state>`, with `unpushed`, from `dev-pod list` of each product with a `[dev_pod]` table. That command also makes Herdr forget the machines of pods that are gone: the one thing the check changes outside git's own records.
* `== <owner/name> <base>`: the newest three commits of `origin/<base>` after a `git fetch`, then `<workflow> failed on <commit>` for each workflow whose newest finished run on the branch did not succeed.
* `== PRs <owner/name>`: `#<number> <title> (<branch>)` and the tests (`passed`, `running`, `failed: <names>`, `no tests`), the approval, `conflicts` and `draft`.
* `== <TEAM>/<label> In Progress`, `In Review`, `Refined` (top level) and `needs owner`: the open issues of each team and label of the products, read in process with the Linear client.
* `page.md is <n> bytes, over 3000: prune it now`, and `notes.md` with 2000, only when over.

The login in the environment wins over `login_from`'s, as everywhere in the client. `hc`, `gh` and `git` are looked up by name on the path; the Needs you list and the dev pods run from `login_from`'s and each product's own `.fomo-bin/fomo`. Each program has a time limit (`hc` 10 s, `git fetch` and each `gh` 30 s, `needs-you list` 10 s, `dev-pod list` 180 s, all Linear lists 60 s) and the parts are read at the same time.

Exit: 0 the check ran, failed parts included (look for `FAILED`); 2 a wrong command line or an unusable settings file.
