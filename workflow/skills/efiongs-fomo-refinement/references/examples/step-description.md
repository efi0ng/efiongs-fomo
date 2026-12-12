Repository: `efi0ng/efiongs-fomo` (`workflow/agents/efiongs-fomo-*.md`, `workflow/skills/efiongs-fomo-quality/`); then a package release.

Apply the plan's Method to the reports the orchestrator reads:

| Report | Defined in | Now (median / max words) |
| -- | -- | -- |
| Step executor report | `efiongs-fomo-step-executor.md`, "What you must return" | 750 / 2408 |
| Map steward report | `efiongs-fomo-map-steward.md`, "Report" | 488 / 1049 |

* The executor's report names the commit and does not list the files changed.
* These forms stay: `Tests: +A -R = net N (budget B)`, one line per probe, `Proposed invariants:`, the Map handoff.

Done when: each report above has a `Reader uses` list, a fixed shape and an example file; the reruns are measured; the before and after sizes are in the report.

Test budget: none (prose only).
Retires: None.

Cards (as of ca6421bb):

* `docs/map/workflow-package.md`, "Gotchas": the quality kernel's body is at most 1500 words.
* `docs/map/orchestrate.md`: the orchestrator reads the executor's `Tests:` line; keep its form.

+++ Evidence plan

* Claims: each report has a `Reader uses` list, a shape and an example; the kept forms are unchanged byte for byte.
* Level: diff review.
* Expected from: `docs/map/orchestrate.md`.
* Must catch: none.
* Not tested on purpose: wording quality beyond the `Reader uses` lists.
* Probes: the quality checker run 3 times on past branches.

+++
