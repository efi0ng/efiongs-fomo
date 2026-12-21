# map-audit

A project's map audit, with no model in its judgement. It is the one place the prompts, the pass's check and the submit read the report grammar and the acceptance rules, so they cannot disagree.

```
map-audit accept          --settings FILE --card CARD --report FILE|-
map-audit next            --settings FILE [--skip CARD,CARD] [--map-check PROGRAM]
map-audit prompt          --settings FILE --card CARD [--program NAME]
map-audit invariant-prompt --settings FILE --card CARD [--map-check PROGRAM] [--state FILE]
map-audit submit          --settings FILE --card CARD [--trial] [--base BRANCH] [--repo OWNER/NAME --client-id ID --key-file FILE]
                          [--map-check PROGRAM] [--state FILE] [--out DIR] [--result FILE]
map-audit --version
```

Every command takes `--root DIR` (the clone, default the current folder). `CARD` is a card's file name.

`accept` is what the first pass runs before it finishes. It checks the clone: only the named card changed in place (a split may add one new card linked from the index and from the card); a protected card never changed; then the card's edit against the report lines. It prints `acceptance check: ok` (exit 0), or one line for each failure (exit 1); exit 2 means it could not run, and a failed git command is always that. The rules are in the package comment of `internal/mapaudit` (`Check`). An invariant list is left as it was: a `corrected` line never excuses an edit of it. Each changed rule line needs its own `removed` or `corrected` line.

`next` prints the first card of `map-check queue` that is not protected and not skipped (exit 1 and `no card to audit` when none is left).

`prompt` prints the first pass's prompt: the file `map_prompt` names, then the word-limit text with the card's body words and limit, the acceptance rules and the command `<program> accept --settings ... --card ... --report -`, then the card under `## Cards`.

`invariant-prompt` is the review session's `commands.second_prompt`. It judges the first pass's edit (the guard, the verdict line in `$REVIEW_FIRST_FINAL`, the word limit, the acceptance check); an edit that fails is undone with its split. It saves what it judged to `--state` (default `map-audit-state.json` in `$REVIEW_OUT`) and prints the `invariant_prompt` file with the card's name and present text, or nothing when `map-check invariants pending` says the list needs no judging or the audit must stop (exit 0 both ways).

`submit` is the review session's `commands.after`:

1. It puts the clone back to the tree the prompt command judged (a file the second pass changed is not used) and judges the first pass again; without a saved judgement it judges the clone now.
2. It applies the second pass's decisions (`$REVIEW_SECOND_FINAL`, when `$REVIEW_SECOND_END` is `ended`) with `map-check invariants apply`. A line whose decision fails its check stays as it is; `Card-invariants-judged:` is written only when every line was decided.
3. It runs the settings' checks. A failure drops, in order, the invariant edit, the split (with the card's edit it came with), the card's edit; a check that still fails with nothing left stops the audit.
4. It commits as the App whose key file it was given, with a `Card-reviewed:` line for a card reviewed in full and a `Card-invariants-judged:` line for a judged list. A card reviewed in full with nothing to change gets an empty commit. When nothing was finished it commits nothing (exit 1).
5. It pushes `<branch_prefix><UTC date>` and opens the pull request into `--base` (default `$REVIEW_BASE` without `origin/`). It requests no review and turns on no auto-merge.
6. It writes the result file (`--result`, default `map-audit-result.json` in `--out`, default `$REVIEW_OUT`): the `mapaudit.Result` type (status `pr`, `trial`, `stopped` or `failed`, branch, pull request, pushed commit, cards, what was reviewed, judged, changed, dropped, what was left out and why, counts, cause and reason). The model, the harness and its spend are the review session's: the job that reads the file fills them from the session's result. Exit 0 for `pr` and `trial`, 1 for `stopped`, 2 for `failed` or a run that could not tell.

The pull request text has these sections, in order: Protected lines changed, Cards, Removed, Corrected, Acceptance check, New cards (only with a split), Invariants, Static checks on the pod.

`--trial` does all but push and open: it needs no key, no client id and no network, commits locally as `map-audit-trial`, and writes `trial.diff`, `trial-commit.txt` and `trial-pr.md` (the title, a blank line, the description) to `--out`.

## A trial by hand

In a clone at the audited head, with the settings file and `map-check` on the path:

```
export REVIEW_OUT=/tmp/trial REVIEW_HEAD=$(git rev-parse HEAD) REVIEW_MODEL=model-id
map-audit prompt --settings audit.toml --card a.md > first.md        # give first.md to the first pass
# the pass edits the clone; its last message goes to /tmp/trial/first.final.md
export REVIEW_FIRST_FINAL=/tmp/trial/first.final.md
map-audit invariant-prompt --settings audit.toml --card a.md > second.md   # empty: no second pass
# the second pass answers with decisions only; its last message goes to /tmp/trial/second.final.md
export REVIEW_SECOND_FINAL=/tmp/trial/second.final.md REVIEW_SECOND_END=ended   # skipped when second.md is empty
map-audit submit --trial --settings audit.toml --card a.md --base main
```

The session sets these variables itself on the pod: `REVIEW_HEAD`, `REVIEW_OUT`, `REVIEW_BASE`, `REVIEW_MODEL`, `REVIEW_FIRST_FINAL`, `REVIEW_SECOND_FINAL` (absent when a pass left no final message) and `REVIEW_SECOND_END` (`ended`, `skipped`, `failed`, `timeout`, `cap` or `limit`). The prompt command runs as `map-audit invariant-prompt --settings S --card C`; the after command as `map-audit submit --settings S --card C --client-id ID --key-file F` with the key file a `[[secret_files]]` entry uploaded.

## The settings file

TOML, every key required:

```toml
protected = ["principles.md", "quality-profile.md"]  # cards never offered and never changed
branch_prefix = "map-audit/"
card_dir = "docs/map"
principles_card = "principles.md"                    # never changed either
map_prompt = "path/to/map-prompt.md"                 # relative to the repository root; each ends with the line "## Cards"
invariant_prompt = "path/to/invariant-prompt.md"
word_limit_command = "count-words"                   # run with sh in the root with card paths appended; prints "<path> <words> <limit>" for each

[[checks]]                                           # the project's own checks, run in the root with sh after the passes
name = "map"
command = "map-check check"
```
