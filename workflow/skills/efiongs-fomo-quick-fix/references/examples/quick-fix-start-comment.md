Quick fix on the owner's word: "quick fix ABC-830 ... The owner asked for the quick-fix lane in so many words." Relayed by the PM.
Fix: `plan_issue` in `tools/pr_queue.py` accepts any team key of one to five letters; the refusal in `submit_pr` (`tools/github_app.py`) says `<key>-<n>-<title>`.
