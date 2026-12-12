# PM relay to the owner

[PR #159](https://github.com/example-org/sample-app/pull/159) passed its merge check at head c1d1862c; its approval is a line in the list.
* [ABC-656](https://linear.app/sample-team/issue/ABC-656) (gitleaks, pip-audit and govulncheck run wherever submit runs; gitleaks reads the branch's commits) is In Review.
* All 3 steps are Done, including [ABC-847](https://linear.app/sample-team/issue/ABC-847) (the new Linux test run in submit).
* Two pod reviews cost 1.07 USD, within the 2.50 USD cap. Every confirmed bug is fixed. Five findings judged unlikely are on the card.
* Owner checks: none. Review report: https://pages.example.com/ABC/ABC-656/pr-report.html
Next: abc-656-submit-checks-everywhere-orch watches the PR. After it merges, [ABC-399](https://linear.app/sample-team/issue/ABC-399) (Trial: run one agent session on a rented Linux machine) can go on: say "continue" in abc-399-linux-dev-box-trial. Its Step 3 can rent a machine for up to 2 USD.
---
**Needs you**

**Question:** File an issue for the Linear client fetching a real token while it points at the stand-in?
**Key:** ABC-656-token
**Why:** It surfaced in the pod review; nothing breaks today.
1. **File it (recommended):** I write it up under the project's label.
2. **Leave it:** it stays a note on the card.

---

# PM message to a session

From the owner, via the PM: yes to the third pod review of PR #159, about 0.55 USD, within the 2.50 USD cap.
Do: record it on [ABC-656](https://linear.app/sample-team/issue/ABC-656) (gitleaks, pip-audit and govulncheck run wherever submit runs) and carry on.
Then: PR #159's old approval is void at f3122db4, so the owner approves again after the review.
