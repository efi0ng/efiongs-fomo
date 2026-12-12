Scan of 2026-12-05, main e31a46d0.

1. What exists:
   - Reuse `measures.run_time`: it counts each run's tests (`reader.parse_log`, skipped left out); `render.run_time` does not print it (`docs/map/quality-measures.md`).
   - Reuse `measures.weekly`: plans, net tests, merge runs, merged and red per week.
   - Total tests on main is computed nowhere. Not on the map.
   - Nothing writes HTML; the report is text or `--json`.
2. Where it runs:
   - The developer's computer, in a checkout with `origin/main` fetched: git and `logstore` (the local `ci-logs` copy). About 16 s today.
3. Invariants and Avoid:
   - Read and print only: no store, no write to `ci-logs` or Linear (`docs/map/quality-measures.md`).
   - Tests use in-memory data. A fake repository only for the reader, the `Merge` join and the command, one per test, never a module fixture.
4. Meets or shares:
   - The merge comment's Measures line: `merge.py` reuses `run_time` and `plan_row`.
   - `test/test_quality_baseline.py` and the timing log `test/timing_log.py`.
5. Must survive:
   - `--until` stays re-derivable; `--scope` defaults to `full`.
   - Existing text and `--json` keys keep their names: add, never rename.
   - Net tests, reds and failures count every scope.
6. Plans in flight:
   - ABC-764 only. It shares no card.
7. Interface rulings and patterns:
   - Text tables only. No page changes.
8. Principles:
   - Fast without large quality loss: use data already read, plus one cheap git count per day. A store is ruled out.
   - Simplest design that works: no store.
   - Portable: git and Python only.

Card guidance:
- `docs/map/quality-measures.md`, "Quality": the command reads and prints; it writes no store.
- `docs/map/quality-measures.md`, "Gotchas": existing `--json` keys keep their names.
- `tools/quality_baseline/render.py`: no card.

Cards read: `docs/map/quality-measures.md`, `docs/map/principles.md`; `tools/quality_baseline/{measures,render,reader}.py`.
