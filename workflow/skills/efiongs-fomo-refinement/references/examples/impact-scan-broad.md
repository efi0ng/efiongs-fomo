Scan of 2026-12-05, main e31a46d0. The issue has two parts: (a) test counts in the quality report; (b) where HTML reports could be served.

1. What already does this:
   - (a) Reuse `measures.run_time`: it counts tests per run; `render.run_time` does not print it (`docs/map/quality-measures.md`).
   - (a) Reuse `measures.weekly`: plans, net tests, merged and red per week. Missing: median suite time, time per test and total tests on main per period. Not on the map.
   - (b) Nothing serves reports today. The PR and plan reports are built by the report writer, published as pages and linked on the plan (`docs/map/session-context.md`).
   - (b) Extend the app's web server only through a release: a new fixed route is added to `routes.fixed_first_segments()` (`docs/map/web-server.md`).
2. Where it runs:
   - (a) The developer's computer, with `origin/main` fetched.
   - (b) A report server runs on the developer's computer or on the hosted server (`docs/map/hosting.md`); neither is proven for this.
3. Invariants and Avoid:
   - (a) The report reads and prints only: no store, no write to `ci-logs` (`docs/map/quality-measures.md`, Avoid).
   - (b) `AGENTS.md`: "Never make a repository public" rules out GitHub Pages from a public repository.
   - (b) "Exposing these routes beyond the home network: the app has no login" (`docs/map/clients.md`, Avoid).
4. Meets or shares:
   - (a) `merge.py` reuses `run_time` for the PR comment's Measures line: a new key must not change it.
   - (a) `test/timing_log.py` counts parametrize cases; measure 1's git count does not.
5. Must survive:
   - (a) Existing text and `--json` keys keep their names: add, never rename.
   - (b) Reports stay attached to the plan in Linear.
6. Plans in flight:
   - ABC-728 (Backlog) decides the server for (b); it is not a step of this plan.
7. Interface rulings and patterns:
   - (b) The phone opens a URL on the computer's address, tappable from an index page (`docs/map/clients.md`, Gotchas). A local file path is ruled out as the report's address.
8. Principles:
   - Fast without large quality loss: (a) uses data already read; a stored history is ruled out.
   - Portable: (b) a Windows-only server is ruled out (`docs/map/principles.md`).
   - Secrets out of normal work: (b) a host that needs an agent-readable credential is ruled out.

Card guidance:
- `docs/map/quality-measures.md`, "Avoid": the command reads and prints; it writes no store.
- `docs/map/quality-measures.md`, "Gotchas": existing `--json` keys keep their names.
- `docs/map/test-suite.md`, "timing log": parametrize cases count in the timing log.
- `docs/map/web-server.md`, "Gotchas": a new fixed route goes in `routes.fixed_first_segments()`.
- `docs/map/clients.md`, "Avoid": no route is exposed beyond the home network.
- `tools/quality_baseline/render.py`: no card.

Cards read: `docs/map/quality-measures.md`, `web-server.md`, `clients.md`, `principles.md`, `session-context.md` (part); `tools/quality_baseline/{measures,render}.py`.
