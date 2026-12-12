## 2026-12-05

### Step 1 (ABC-818): done, commit `7342dde9`

* Done:
  * An import held back by a rate limit, an open export or another blocker is retried when the offer returns, and only then. A file it already tried is forgotten when a reading holds it by a blocker.
  * A held import writes no failure note. A failed one going back still writes both notes.
  * The page's import words come from `Inputs.Tried` (decision 9).
  * The change file `changes/abc-764-held-import-retries.md` says PATCH.
* Verified:
  * `go vet ./...` clean and `go test -count=1 ./...` green on go1.27.4.
  * Red by mutation: without the tried check, `TestTheAutomaticImportStartsOnlyWithTheSwitchOnAndOncePerFile` fails. With the failure note marked a blocker, the "it failed before" rows fail.
  * Python: the new tests fail against the old `import_sequence.py` (4 failed) and pass with the fix. Two files, 28 passed in 8.19 s. The time check (report only) passed.
* Tests: +5 -0 = net 5 (budget: 3 Go functions, about 8 rows, 2 pytest cases). Over by one Go test for the switch (claim 7) and one for decision 9's words (claim 12). Each is a claim of the evidence plan.
* Deviations: none from the step. Choices the plan left open: `Decide` takes `tried`; `autoImporter.offers` returns the ids and the held id from one decision; Python marks holds with a `Held(str)` reason.
* Decision for the owner: between an automatic start and the reading that shows it running, the page can for a moment say "it could not import this one by itself: press Import to try again". Left as it is: it is momentary, and a fix needs the words to know a command is starting.
* For later steps: None.
