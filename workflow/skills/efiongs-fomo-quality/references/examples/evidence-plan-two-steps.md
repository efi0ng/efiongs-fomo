ABC-809 (Step 2): evidence plan

Claims:
1. "Imported" only when the ledger holds the new rows, also on the fake.
2. A decision test on the fake keeps its claim; "nothing written" is no `write` call.
3. Every parsed query form runs on the real database in a kept end-to-end test.
4. The rejected end-to-end asserts a real cause.
Level: in-process on the fake for 2; real end-to-end for 1, 3 and 4.
Expected from: `import-verdict.md`, `import-job.md`; the step's query form list; the retired tests' assertions.
Must catch: claim 1 (an import with nothing written), claim 4 (a rejected run with an empty cause).
Not tested on purpose: the database's own insert and commit; the rest of `test_import_cli.py`.
Test budget: 0 new.
Retires: the four tests the step lists, each into the imported or rejected end-to-end.
Probes:
- Claim 1: the fake answers the import with no write; a test must go red.
- Claim 3: the query log on the four runs, compared with the step's query forms.

ABC-810 (Step 3): evidence plan

Claims:
1. The scope comes from the merged ledger's own table, including a deleted `.py` file.
2. The scope code runs with no secret in its environment.
3. Each of the 12 failure modes of the scope run gives a full scope with its reason.
Level: in-process for 2 and 3; two real end-to-end tests for 1.
Expected from: `import-scope.md`, `import-verdict.md`; a literal list of environment names; the `-z` form of the file listing.
Must catch: claim 2 (a secret in the nested run), claim 1 (a result only the merged table gives).
Not tested on purpose: `cat-file --batch`.
Test budget: 1 new in-process.
Retires: the deleted-python-file test, into the scope end-to-end.
Probes:
- Claim 2: add a name to `KEPT_ENVIRONMENT`; the literal-list test must fail.

Fix in the steps:
- Step 2: copy the query form list from the Agent notes to `Done when`.
- Step 3: add "no secret in the environment" to `Done when`.

For the owner:
- Retires: the four tests of Step 2 and the one of Step 3.
- Spend caps: None.
- Steps to split or add: None.
- Catching tests: None.

Not checked: the real worker run.
