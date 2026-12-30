---
paths:
  - browsertest
  - .github/workflows/check-jobs.yml
  - .github/scope.sh
  - internal/monitor/model/sample_test.go
  - internal/monitor/model/variants_test.go
  - internal/monitor/model/testdata
---
# Monitor page browser tests

## What it is
The Monitor's page (`internal/monitor/window/page.html`) drawn in real browsers: Chromium (the Windows window's engine) and WebKit (the Mac window's). Each test names its engine as its first subtest level.

* `browsertest/`: a test-only Go module of its own, using `playwright-go`. `page_test.go` holds the helper, the stand-in for the window's bindings and tests of its own; `view_test.go` holds the shape of a model as the tests read it, with no test; `pods_test.go`, `page_views_test.go`, `runner_test.go` and `spend_test.go` hold the other tests.
* `internal/monitor/model/testdata/*.json`: every model the tests draw. The Monitor's own Go tests make each from readings (`sample_test.go`, `variants_test.go`) and fail when a file differs from the code's output.
* The `scope` and `browser` jobs of `.github/workflows/check-jobs.yml` run it, judged by `check` in `check.yml` ([quality profile](quality-profile.md), Test levels). `scope` decides from one list of paths in `.github/scope.sh` (it also decides the Mac tests and fresh runs), reads the changed paths NUL-separated (`git diff -z`) so a path Git would quote still matches, and says yes when it cannot read the base. `browser` runs unless `scope` succeeded and said exactly `no`.
* Locally: set `PLAYWRIGHT_DRIVER_PATH` and `PLAYWRIGHT_BROWSERS_PATH`, then `go test -run '/chromium' .` in `browsertest/`.

## Runs on
Linux, in the base of the [pod image](pod-image.md), pinned by tag and digest; locally wherever a driver and browsers are installed (WebKit needs system libraries a pod may lack).

## Used by
The `check` workflow on a pull request that can change the page; the [Monitor](monitor.md) it tests.

## Touches
The page and the model the [Monitor](monitor.md) sends it; the image's browsers and Playwright driver; [release](release.md) only by not touching it: test code and testdata move no tool's source hash.

## Gotchas
* The image's Playwright and `playwright-go` in `browsertest/go.mod` are one version. A bump is one pull request: change `go.mod`, let `Pod image` build the base on the branch, then write its tag and digest in `check-jobs.yml`; the job fails until then. The digest decides which image runs.
* A change anywhere that alters a model the tests draw changes the JSON files too: `UPDATE_SAMPLE=1 go test ./internal/monitor/model/` rewrites them, then read the diff. A variant that shows nothing of what it is for fails its own check.
* The scope list leaves out the window's Go files: the tests stand in for the bindings, so a change there is not drawn.
* The image has neither Segoe UI nor Consolas, so assertions read the model and the page's text, never pixels or fonts. A tab's content may lie below the fold there: check order, not "inside the window"; only the balance line and the status bar must be in it.
* An overflow found in the image is a fault of the page, fixed there with a Monitor change file.
* A pull request that changes `check.yml` or `check-jobs.yml` always runs the browser tests.
* The driver returns integers as `int` and floats as `float64`.
* No Go-made model carries `"warnings": null` (`words.Decide` makes it an empty list), so the page's guard for it is not drawn by any test.

## Avoid
None known.

## Removed
Microsoft's Playwright image and the driver cache: the `browser` job runs in the pod image's base.

## Quality
* **What matters most:** reliability (a page fault fails by the test's name, in both engines), then maintainability, then performance (the browser job runs only where a change can break the page).
* **Evidence a change needs:** a new or changed test fails when the page fault it covers is put back, in both engines.
* **Only the owner checks:** the window's look on the machine.
