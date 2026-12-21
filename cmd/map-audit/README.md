# map-audit

The judge of a project's map audit, with no model. It is the one place the pass and the submit read the report grammar and the acceptance rules, so they cannot disagree.

```
map-audit accept --settings FILE --card CARD --report FILE|- [--root DIR]
map-audit next   --settings FILE [--skip CARD,CARD] [--map-check PROGRAM] [--root DIR]
map-audit --version
```

`accept` is what the pass runs before it finishes. It checks the clone at `--root`: only the named card changed in place (a split may add one new card linked from the index and from the card); a protected card never changed; then the card's edit against the report lines. It prints `acceptance check: ok` (exit 0), or one line for each failure (exit 1); exit 2 means it could not run, and a failed git command is always that. The rules are in the package comment of `internal/mapaudit` (`Check`). An invariant list is left as it was: a `corrected` line never excuses an edit of it. Each changed rule line needs its own `removed` or `corrected` line.

`next` prints the first card of `map-check queue` that is not protected and not skipped (exit 1 and `no card to audit` when none is left).

The settings file (TOML, every key required):

```toml
protected = ["principles.md", "quality-profile.md"]  # cards never offered and never changed
branch_prefix = "map-audit/"
card_dir = "docs/map"
principles_card = "principles.md"                    # never changed either
map_prompt = "path/to/map-prompt.md"
invariant_prompt = "path/to/invariant-prompt.md"
word_limit_command = "count-words"

[[checks]]                                           # the project's own checks, run after the pass
name = "map"
command = "map-check check"
```
