# Plan report data: ABC-765

ISSUE: ABC-765
PLAN_TITLE: Reindex: use statement byte size to decide whether moved files need a re-parse
DATE: 2026-12-05
SLUG: abc-765-reindex-size-reuse
PURPOSE: Reindex after a move (e.g. one drive to another) should not re-parse every statement whose file is unchanged; parsing is slow on thousands of files. Parse only when the size says the file changed or nothing usable is known. Serves "fast without large quality loss" and "the simplest design that works" (no timestamps or signatures).
OUTPUT: <the path the session names>

## What you're agreeing to

* You will hardly notice: Reindex after a move stops re-parsing every statement whose file is unchanged, so it takes less time.
* The first Reindex after deploy saves every local `.meta` once, about 1,400 files in the real archive. A read-only check found no key lost in any of them.
* Underneath: 1 rule on 1 card; 15 decisions, 8 in the table and 7 in the last section.

## Steps (1)

Flow: Step 1 (ABC-766) makes Reindex reuse a statement's stored figures when its size matches.
Boxes: Step 1 | ABC-766 size reuse | Reindex

1. [ABC-766](https://linear.app/sample-team/issue/ABC-766): Reindex reuses stored figures when the statement size matches.

## Open items (0)

None.

## Cost and your checks (4)

* **Spend:** none. No rented machines.
* **Your check:** none required. Optional, after deploy: the first Reindex of a moved archive logs no "Parsing statement" lines for unchanged files.
* **Your setup:** none.
* **The PR review shows:**
  * the diff in `tally/statement_meta.py` and `tally/archive.py`
  * the test fixtures and the new tests
  * `changes/abc-765-reindex-size-reuse.md` (PATCH)

## Left out on purpose (5)

* Timestamps, signatures or hashes.
* Detecting same-size edits: by design.
* Better detection of duplicate statements: [ABC-767](https://linear.app/sample-team/issue/ABC-767).
* Writing the byte size from import, split and merge.
* Changing `total_kib` units: the totals page and its sorts read KiB.

## Where to push back (6 points, 6 fixed)

Fixed:

1. [Fixed] Too loose: a failed read now becomes permanent. | Reply: A parse that reads zero rows now changes nothing and records no bytes; the next Reindex tries again.
2. [Fixed] Unreviewed archive-wide write: the backfill rewrites every local `.meta`, and a rewrite drops keys `StatementMeta` does not model. | Reply: Checked, no change needed: all 1,404 files in both archives round-trip through `load_file` and `to_json` with no key lost (read only).
3. [Fixed] More exposure to a crash with no handler: one `.meta` held open aborts the first Reindex partway. | Reply: A save that fails with `OSError` is logged and that statement skipped; the next Reindex retries.
4. [Fixed] Decision 5 misstated today's behaviour. | Reply: Decision 5 rewritten.
5. [Fixed] Too costly for the Purpose: the separate missing-file branch and its test cover only a race window that the zero-row guard already makes safe. | Reply: Branch and test dropped; the failed-parse rule covers it.
6. [Fixed] The impact scan contradicted the code: `_statement` and `_save_meta` set no `total_kib` (it is 0), and `index_archive` has one caller, `tally/reindex.py:25`, not startup. | Reply: Fixed in the impact scan section.

## What changes with this plan (8 changes · 2 high · 4 medium · 2 low, folded)

| Change | Detail |
| --- | --- |
| High impact | |
| The first Reindex after deploy saves each local `.meta` once, adding the file's exact byte size and parsing nothing. [asked] | |
| Reindex stops re-parsing a statement only because its path changed. It reuses the stored figures when the size matches, and parses when the size differs, even at the same path, or when nothing usable is known. [asked] [changed rule] [card: meta-files] | A reindex parses a local statement only when never parsed, with no usable size or a different size; a path change alone does not. Was: a reindex parses a local statement whose path changed. |
| Medium impact | |
| A parse of an unreadable file no longer crashes Reindex: the stored figures stay, no size is recorded, and the next Reindex tries again. [decided] | Decided: recording a size would make a temporary failure permanent. |
| A `.meta` that cannot be saved is logged and skipped, and Reindex goes on; the next Reindex retries it. [decided] | Decided: one file held open would abort the first Reindex partway. |
| Every Reindex now reads the size of each local `.csv`, about 1,400 files on the local external drive. [decided] [assumed] | Decided: accepted with the first-Reindex save. Settled by timing the first Reindex. |
| A file replaced by import, split or merge may cost one extra parse at the next Reindex: those writers keep writing `total_kib` only. [decided] [assumed] | Decided: less code, at one parse per replaced file. Settled by the Reindex logs after the change. |
| Low impact | |
| Each `.meta` gains an optional exact-byte-size field. `total_kib` stays in KiB. [asked] | |
| The `.meta` file version does not change, so no file counts as out of date. [decided] | Decided: a bump would make every file out of date and parse it. |

## Other decisions (7 decisions · 0 assumed)

* A missing `.csv` on a local `.meta` has no branch of its own: the failed-parse rule keeps the figures, and a changed path is still saved. Ref: `tally/archive.py:50-52`
* Preserved: ID assignment, the `file_version < 3` regeneration, `process_meta_file`, the `.locked` flag, `_save_over_fresh` race safety, and the path, URL and totals updates after a move.
* A usable size is a byte size above 0 or a `total_kib` above 0. The bytes come from `os.stat`, not the parser; size reuse applies only to current-version files with an ID. Ref: `tally/utils.py:104-135`, `tally/api.py:244-249`
* The backfill stats the file again inside `_save_over_fresh` and records bytes only if the fresh `total_kib` still matches in whole KiB. Ref: `tally/archive.py:205-228`
* No catching tests; shipping is light. Ordinary tests prove the claims that must be caught.
* The backfill loses nothing: all 1,404 files in both archives round-trip with no key lost (read only, 2026-12-05).
* Duplicate detection is out of scope: only the zero-row guard. Better detection is [ABC-767](https://linear.app/sample-team/issue/ABC-767).
