# map-caretaker

A project's map caretaker, with no model in its judgement. It is the one place the prompts, the pass's check and the submit read the report grammar and the acceptance rules, so they cannot disagree.

```
map-caretaker accept          --settings FILE --card CARD --report FILE|-
map-caretaker next            --settings FILE [--skip CARD,CARD] [--map-check PROGRAM]
map-caretaker prompt          --settings FILE --card CARD [--program NAME]
map-caretaker invariant-prompt --settings FILE --card CARD [--map-check PROGRAM] [--state FILE]
map-caretaker submit          --settings FILE --card CARD [--trial] [--base BRANCH] [--repo OWNER/NAME --client-id ID --key-file FILE]
                          [--map-check PROGRAM] [--state FILE] [--out DIR] [--result FILE]
map-caretaker run             --dir DIR --project DIR --repo URL --session FILE --secrets FILE
                          --client-id-secret NAME --key-file-secret NAME [--model-key-secret NAME]
                          [--pod-cap-env NAME] [--model-cap-env NAME] --review PROGRAM --pool-login DIR
                          [--deploy-key-file FILE] [--program NAME] RUN_ID CARD [DROPPED_PR]
map-caretaker --version
```

Every command except `run` takes `--root DIR` (the clone, default the current folder). `CARD` is a card's file name.

`accept` is what the first pass runs before it finishes. It checks the clone: only the named card changed in place (a split may add one new card linked from the index and from the card); a protected card never changed; then the card's edit against the report lines. It prints `acceptance check: ok` (exit 0), or one line for each failure (exit 1); exit 2 means it could not run, and a failed git command is always that. The rules are in the package comment of `internal/mapcaretaker` (`Check`). An invariant list is left as it was: a `corrected` line never excuses an edit of it. Each changed rule line needs its own `removed` or `corrected` line.

`next` prints the first card of `map-check queue` that is not protected and not skipped (exit 1 and `no card to audit` when none is left).

`prompt` prints the first pass's prompt: the file `map_prompt` names, then the word-limit text with the card's body words and limit, the acceptance rules and the command `<program> accept --settings ... --card ... --report -`, then the card under `## Cards`.

`invariant-prompt` is the review session's `commands.second_prompt`. It judges the first pass's edit (the guard, the verdict line in `$REVIEW_FIRST_FINAL`, the word limit, the acceptance check); an edit that fails is undone with its split. It saves what it judged to `--state` (default `map-caretaker-state.json` in `$REVIEW_OUT`) and prints the `invariant_prompt` file with the card's name and present text, or nothing when `map-check invariants pending` says the list needs no judging or the audit must stop (exit 0 both ways).

`submit` is the review session's `commands.after`:

1. It puts the clone back to the tree the prompt command judged (a file the second pass changed is not used) and judges the first pass again; without a saved judgement it judges the clone now.
2. It applies the second pass's decisions (`$REVIEW_SECOND_FINAL`, when `$REVIEW_SECOND_END` is `ended`) with `map-check invariants apply`. A line whose decision fails its check stays as it is; `Card-invariants-judged:` is written only when every line was decided.
3. It runs the settings' checks. A failure drops, in order, the invariant edit, the split (with the card's edit it came with), the card's edit; a check that still fails with nothing left stops the audit.
4. It commits as the App whose key file it was given, with a `Card-reviewed:` line for a card reviewed in full and a `Card-invariants-judged:` line for a judged list. A card reviewed in full with nothing to change gets an empty commit. When nothing was finished it commits nothing (exit 1).
5. It pushes `<branch_prefix><UTC date and time>` (`YYYY-MM-DD-HHMMSS`, so a same-day rerun never meets the closed pull request's branch) and opens the pull request into `--base` (default `$REVIEW_BASE` without `origin/`). It requests no review and turns on no auto-merge.
6. It writes the result file (`--result`, default `map-caretaker-result.json` in `--out`, default `$REVIEW_OUT`): the `mapcaretaker.Result` type (status `pr`, `trial`, `stopped` or `failed`, branch, pull request, pushed commit, cards, what was reviewed, judged, changed, dropped, what was left out and why, counts, cause and reason). The model, the harness and its spend are the review session's: the job that reads the file fills them from the session's result. Exit 0 for `pr` and `trial`, 1 for `stopped`, 2 for `failed` or a run that could not tell.

The pull request text has these sections, in order: Protected lines changed, Cards, Removed, Corrected, Acceptance check, New cards (only with a split), Invariants, Static checks on the pod.

`--trial` does all but push and open: it needs no key, no client id and no network, commits locally as `map-caretaker-trial`, and writes `trial.diff`, `trial-commit.txt` and `trial-pr.md` (the title, a blank line, the description) to `--out`.

## A trial by hand

In a clone at the audited head, with the settings file and `map-check` on the path:

```
export REVIEW_OUT=/tmp/trial REVIEW_HEAD=$(git rev-parse HEAD) REVIEW_MODEL=model-id
map-caretaker prompt --settings audit.toml --card a.md > first.md        # give first.md to the first pass
# the pass edits the clone; its last message goes to /tmp/trial/first.final.md
export REVIEW_FIRST_FINAL=/tmp/trial/first.final.md
map-caretaker invariant-prompt --settings audit.toml --card a.md > second.md   # empty: no second pass
# the second pass answers with decisions only; its last message goes to /tmp/trial/second.final.md
export REVIEW_SECOND_FINAL=/tmp/trial/second.final.md REVIEW_SECOND_END=ended   # skipped when second.md is empty
map-caretaker submit --trial --settings audit.toml --card a.md --base main
```

The session sets these variables itself on the pod: `REVIEW_HEAD`, `REVIEW_OUT`, `REVIEW_BASE`, `REVIEW_MODEL`, `REVIEW_FIRST_FINAL`, `REVIEW_SECOND_FINAL` (absent when a pass left no final message) and `REVIEW_SECOND_END` (`ended`, `skipped`, `failed`, `timeout`, `cap` or `limit`). The prompt command runs as `map-caretaker invariant-prompt --settings S --card C`; the after command as `map-caretaker submit --settings S --card C --client-id ID --key-file F` with the key file a `[[secret_files]]` entry uploaded.

## The settings file

TOML, every key required except `principles_file`, and `principles_card` where `principles_file` is named:

```toml
protected = ["principles.md", "quality-profile.md"]  # cards never offered and never changed
branch_prefix = "wip/map-caretaker-"                    # with land = true branches must be wip/<plan>-shaped (the queue takes only wip/<plan>)
card_dir = "docs/map"
principles_card = "principles.md"                    # never changed either
# principles_file = "/path/to/principles.md"         # for a repository with no principles card (see below)
map_prompt = "path/to/map-prompt.md"                 # relative to the repository root; each ends with the line "## Cards"
invariant_prompt = "path/to/invariant-prompt.md"
word_limit_command = "map-check words"               # run with sh in the root with card paths appended; prints "<path> <words> <limit>" for each

[[checks]]                                           # the project's own checks, run in the root with sh after the passes
name = "map"
command = "map-check check"
```

`map-check words [--root DIR] [--limit N] PATH...` is the Factory's word counter: it counts the words after the front matter, with a limit of 6000 unless `--limit` says otherwise. A card over the limit is printed like any other (exit 0); a path it cannot read is named on stderr (exit 1).

`principles_file` is a path, relative to the repository root or absolute, that holds the principles when the repository has no principles card. `principles_card` may then be left out (one of the two is required). When it is named, the invariant pass is told to read it and `map-check invariants apply` is given it, even beside a `principles_card`, which stays protected. A relative file is read as the audited head has it, so it must be committed; an absolute one is read from disk, and lets the file sit where the passes cannot write (the pod must be able to read it, the pass included). A file that cannot be read stops the invariant pass with that reason in the pull request; the first pass's edit still lands. An older release of `map-caretaker`, `landing` or `ci-box` refuses the key: move those first.

## run: the job on the box

`run` is what the box's job service starts for each audit (`ci-box` writes the kind: a job of kind `map-caretaker`, which takes a run id, a card file name and, for a rerun, the digits of a dropped pull request's number). It runs as the box's own user, never root, and does no git or pod work of its own beyond what is below.

`--project DIR` names a copy of the project's repository (a central Droplet keeps one): the job reads the branch audited, the target (`[plan] base`), and the settings file (`[[daemon.caretaker]] settings`) from its `factory.toml` (it needs `[plan]`, `[daemon] owner` and that entry, no `[landing]` table), and runs nothing of the project's on this box: in place of the card's word count, the first pass's prompt gives `word_limit_command` to run on its pod, the job's clone checks a tracked symlink out as a plain file, and `review session` is told to read no `.env` of the clone (`--settings-from` the run's folder).

1. It reads the App's client id, the path of the App's key file and, when `--model-key-secret` is given, the model's key, from the box's secrets file (`--secrets`). Each one missing is named, never shown.
2. It makes a clone of its own in `<dir>/map-caretaker/clone` at the head of the target (a shallow fetch; an ssh `--repo` uses `--deploy-key-file`) and reads the settings file and `--session` from it, so a branch can never change what the audit may spend or edit. It refuses when the settings protect no card, the card is protected or missing, the session settings' `base_branch` is not the target, the harness is not OpenCode, or the session settings do not upload `MAP_CARETAKER_APP_KEY` and `MAP_CARETAKER_CLIENT_ID` as `[[secret_files]]` (the pod could not publish).
3. The caps are the settings' `--pod-cap-env` and `--model-cap-env` (the job service's environment is the box's settings file), each above 0 and at most the session settings' own `pod_cap_usd` and `model_cap_usd`; a setting left out or empty is the session settings' value, and a bad value is a refusal, never the default.
4. It writes the filled session settings (`run/session.toml`: the caps and `record_dir`) and the first pass's prompt (`run/prompt.md`) and starts `review session --plan map-caretaker --branch TARGET --head HEAD --asked-by schedule --asked-for "map-caretaker RUN_ID"`, once. The keys go to it in its environment (`MAP_CARETAKER_APP_KEY` and `MAP_CARETAKER_CLIENT_ID`, the model key under the session settings' `model_key_env`), never on its command line; every line it prints is scrubbed of them again before it is said or kept (`run/tool-output.log`).
5. It writes `<dir>/map-caretaker/job.json` (the type `audit.Answer`): when it started, the card, then either the audit's result with the session's harness, model and model dollars, or why there is none. Its cost is the pod's charge, plus the model's only on the paid route (a subscription's figure is an estimate and stays out of the sum).

A rerun's third argument is a dropped caretaker pull request (closed for a conflict). The job reads it through the API with the App's key: it must be by the App, on the settings' `branch_prefix`, and name this card in its Cards section. It fetches `refs/pull/<n>/head` with depth 2 (and the first commit itself when that is not the head) and gives the first pass the diff of the card, of a split's new cards and of the index, with the description's findings, as a starting point to keep only where it still holds. The clone stays at the target's head: settings, caps, prompts, `accept` and `submit` read and judge only that tree. A pull request that cannot be read or fetched, or is not the caretaker's for this card, is said in the job's output and the pass runs from scratch.

How a run ends, as the answer says it: a result; `no_pod` (the pool had none: exit 3 and "no pod", nothing paid); `refused` (nothing leased: a missing key, a bad cap, the model login unavailable, the settings); `cause` with the cost when the session did not run or left no result of the audit (the after command's exit and the tail of its output); `cause` with no cost when the session ended with no result, since a pod may have been paid for. The job's own exit status is 0 whenever the answer was written.

The session's record is in `<dir>/map-caretaker/run/record/<run id>/`, scrubbed by `review`, and stays on the box.

### The session settings

A `review session` file as `cmd/review/README.md` describes it, with `commands.second_prompt` and `limits.second_seconds` for the invariant pass, `base_branch` the target, no `[pool]` or `ssh_key_file` (the pool login is `--pool-login`), and:

```toml
[[secret_files]]
env = "MAP_CARETAKER_APP_KEY"
file = "/work/review/keys/app.pem"

[[secret_files]]
env = "MAP_CARETAKER_CLIENT_ID"
file = "/work/review/keys/client_id"

[commands]
second_prompt = 'map-caretaker invariant-prompt --settings tools/audit.toml --card @CARD@'
after = 'map-caretaker submit --settings tools/audit.toml --card @CARD@ --client-id "$(cat /work/review/keys/client_id)" --key-file /work/review/keys/app.pem'
```

The prompt and after commands are the project's own text; the pod needs `map-caretaker` and `map-check` from `setup` or `install`. The review gives only the after command an argument, so the job writes the card's file name (held to a plain `*.md` name) in place of `@CARD@` in both commands, and refuses settings whose commands lack the mark. The `run` command keeps OpenCode's data under `$REVIEW_PASS_DIR/data` (as the repository's own `review.toml` `run` does, `XDG_DATA_HOME="$REVIEW_PASS_DIR/data"`), or the audit's spend reads as not known in full; the job refuses one that does not. `record_dir`, `pod_cap_usd` and `model_cap_usd` are replaced by the job.

### A project's set-up

* The central Droplet's box file has a `[product.caretaker]` table for the product (`cmd/ci-box/box.example.toml`): the session settings, the secrets that hold the App's client id and key file and the model key, and the cap settings. `ci-box` writes the job's kind and its time limit, which is the Factory's own; the schedule's period is the setting `SWEEP_MAP_CARETAKER_DAYS`.
* The project's `factory.toml` has the `[[daemon.caretaker]]` entry the schedule reads (`name = "map"`, the only name until projects define their own; `settings` and `priority` required; `labels`, `days_without_ok`; `land` and `author` to let the daemon land an audit's pull request with no approval, refused at load without the author, the settings file and a protected card). A repository with no landing queue is a `[[caretaker]]` table of the daemon's file: with `land` on the daemon approves the pull request and GitHub merges it, so the daemon merges nothing there.
* The App's key file and client id are sent with `ci-box secrets push`.

### A trial of the job

On a box, as its job user, run the command the job service file gives for the kind (`job-runner.toml`, `[kinds.NAME] command`) with `--trial` and a run id and a card, with the caps lowered in the box's settings for the trial (a trial may spend up to $3 in all): `map-caretaker run ... --trial 20261221-030000 a.md`. `--trial` makes the pod's submit commit in the pod and push and open nothing; without it the run publishes a real pull request. Then read `<dir>/map-caretaker/job.json` and `run/tool-output.log`. The first full run on the box is the owner's watched one.
