# The review run

How a session reviews a finished branch before it is submitted: one OpenCode session (model `gpt-6.2-sol`, thinking medium) on a leased pod reads the branch's diff against `origin/main`, with the whole source beside it, and reports whether the plan's claims are shown, what is wrong and what looks wrong. The tool, its flags and the result are in `cmd/review/README.md` and on the [review card](map/review.md); the settings are `review.toml` at the root. The tests the run writes for its findings are never added to the branch.

`<launcher>` below is the clone's `.fomo-bin/fomo` (a worktree has none: run it by the clone's path, `../../efiongs-fomo/.fomo-bin/fomo` from inside the worktree in the usual layout); the run takes its settings from the clone and needs no `--settings-from`.

## When

At Shipping, once the steps are done, the checks pass and the head is pushed with a draft pull request open (the run's cost is posted there). A quick fix gets the same review as a plan, one for each pull request.

* A branch that changes any code gets the pod review, whatever its size, deletions included. A prose-only branch gets the local challenger instead (`efiongs-fomo-plan-challenger`, branch mode). The test is one command; it prints `yes N` (review) or `no N` (challenger):

  ```
  <launcher> review needed --base origin/main --exclude 'docs/,*.md,changes/,images/,LICENSE' --min-lines 1 --count-deleted
  ```

* Where the pod review cannot run (it prints `review: not run (<reason>)`), the challenger runs in branch mode on the whole branch, and its points go where the review's push-back would.
* An installed `review` older than the settings' `harness` key refuses the file (`unknown key harness`), spends nothing and runs nothing: the challenger stands in for that answer too, until the tools release is installed.

## Steps

1. **Write the two prompt files** under `tmp/review/` (the worktree's, not committed) from the templates below: the review template with its blanks filled from the plan's refinement (the plan, each step with its evidence plan, the progress log's path), and the triage template as it is. Never invent a claim.
2. **Start the run** in the background, from the worktree, once per head (the result file is named after it):

   ```
   <launcher> review run --config review.toml --plan <plan> --branch wip/<plan> --head <head> \
     --prompt tmp/review/review-prompt.md --triage-prompt tmp/review/triage-prompt.md \
     --result tmp/review/review-<head>.json --heartbeat tmp/review/review-<head>.heartbeat.json \
     --pr <draft PR> --pool-login <login folder>
   ```

   `--pool-login` may be left out where `POD_POOL_LOGIN` names the folder. The run needs the owner's ChatGPT login (asked for over the broker from the Monitor, before anything is leased: `[model_login]` in `review.toml`; the paid key `model_key_env` names, in the environment or the settings checkout's secrets files, is only the fallback the Monitor's paid-key setting allows) and the head pushed to `origin`; with no login folder it is refused naming the missing login file. On a machine with no pool login (a dev pod) the command is instead:

   ```
   <launcher> review ask --config review.toml --pr <draft PR> --plan <plan> --head <head> --result tmp/review/review-<head>.json
   ```

   which asks the answering service on the pull request and reads the record from the CI bucket. `run --pr` and `ask` never both pay for one head.
3. **Read the result** (`tmp/review/review-<head>.json`, and the record in `tmp/review/_records/<run id>/`): the counts and cost from the command's own lines, then `findings.json` by field (`jq`), never whole. Copy every `left_out` line to the progress log, and write a `Finding:` line there for each other finding. Act on the findings that pass, those in `correctness` and `push_back`: a confirmed one in the plan's own work (its test failed and was judged a code bug) goes back to the branch as one remediation, and so does one with no test once you have run its command yourself and its output shows the claim; report a push-back point only once you have opened its proof and it shows the claim. An incidental finding follows the guide's "What to do with one that passes". An evidence gap is reported in the pull request. When the first `left_out` line says the guide could not be read, nothing is rated: rate each finding by the guide and check its proof before you act on it or show it. The run judges its own failures: do not re-judge the wrong tests. A `left_out_note` in the result says `left_out` has another shape: read it as it is. A run that did not run says why in `not_run`.
4. **Report** in the progress log and the pull request: the counts, each confirmed bug with its fix, the pod and model costs. A `left_out` line goes in the progress log only. A run is not repeated after the fixes: a paid run per head, the owner's word for another. When the wrong-test rate (`review rate`) is often high, tighten the review prompt, not the triage.

## Limits

Set in `review.toml` and enforced by the tool: the model's spend is capped at $2.00 a run (both passes), the pod's cost at $0.50, no output for 15 minutes stops the run and removes its pod. A branch cannot raise them for its own run: the tool compares them with `origin/main`'s file, and a raise is a pull request the owner approves. The prompt's rules: tests only in `catch/` (package `catch`, in-process Go tests), about ten at most, each short and aimed at one finding; no commits, no pushes.

## Tools on the pod

The pod uses the Go, Node, OpenCode and Go libraries of the [pod image](../images/pod/README.md) where each is at the version `review.toml` names, and downloads it otherwise; the record's report says which. A download has 30 seconds to start and 3 minutes to finish, and one that fails stops the review by name. One exception: where the image has an OpenCode of another version than the wanted one and the wanted one cannot be installed, the review runs on the image's; the report's first line (the result's `harness_version`) names the version and the reason, and the result's one line and the cost comment say it. The `Pod image` workflow runs `setup`, `install`, `check` and `report` in the Factory's image with the network off (in a new image before its push), on a change to `review.toml`, `go.mod` or `go.sum` too.

## Review prompt template

```
You review one branch of this repository. You are not its author. Read the diff of <branch> against origin/main (`git diff origin/main...HEAD`: everything the plan changed), with the whole source checked out beside it for context.

The plan: <the plan's description>
Its steps, each with its evidence plan: <each step's text and evidence plan>
If there are no steps and the plan's text holds no evidence plan, this is a quick fix: its claims are the plan's own "Done when" and the short plan that starts the progress log. Check those in job 1.
What was run and found while building it: <the progress log's path>

When there is a finding to weigh, first read https://raw.githubusercontent.com/efi0ng/efiongs-fomo-agents/main/skills/efiongs-fomo-quality/references/findings.md, docs/map/quality-profile.md and docs/map/principles.md. If you cannot read the guide, say so in the first `left_out` line and report every finding without ratings. Otherwise each correctness `title` and push-back `point` starts with a line `Impact: <level>; likelihood: <level> - <why>`, and a finding that does not pass goes in `left_out`, in the guide's line form.

Do three jobs in one pass.
1. Evidence: for each claim of each step's evidence plan, say whether the branch's own tests or runs show it. Every claim has a `how`. Shown: a reference on one line (a test id, a command and its result, a path and line), never reasoning. Not shown: one sentence on what is missing.
2. Correctness: find wrong conditions, missed cases, races, error paths that lose data, leaks. For each, write a catching test in catch/ (Go, package `catch`) that fails because of the defect. A correctness finding needs that failing test, or, where a test cannot show it, a command and its output in `evidence`. The tests are in-process only (no network, no real credentials), about ten at most, each short and aimed at one finding; run them with `go test ./catch/...` and fix a test that is wrong, but not the code under test: a test that fails because the code is wrong stays failing.
3. Push-back: name choices that look wrong, each with the evidence. A `point` starts with its `Impact:` line, then has a summary (a label of a few words that stands alone and does not soften the claim), the claim in one sentence, `Cost if left:` one sentence, `Change:` one sentence. Also report, as a push-back point, any behaviour change in the diff that the plan's text does not name.

Do not edit anything outside catch/ and the findings file. Do not commit, push or install packages.
```

## Triage prompt template

The tool appends the review prompt's claims, the failing tests, their output and where to write the verdicts.

```
You are triaging failing tests that another session wrote against a branch. The repository is checked out here; the tests are in catch/ and `git diff origin/main...HEAD` is what the branch changed.

For each failing test, read the test, the code it exercises and the diff, and decide:
- "code_bug": the claim the test checks is one the plan asked for, the test checks it correctly, and the code does not do it. Give the file and line of the wrong code and what it does instead, in one sentence.
- "wrong_test": the code does what the plan asked and the test expects something else (a wrong assumption, a behaviour the plan never claims, a bad setup). Give the reason in one sentence.
Decide only from the plan's claims, the code and the test; a failing test is not evidence by itself. When you cannot decide, give "undecided" and say in "reason" what you could not check: a guessed verdict is never read again.

Never edit a test or any code, never commit, push or install packages; the only file you write is the verdicts file. You may run `go test ./catch/ -run <name>` to look at a failure. Say in one line per test what you decided.
```
