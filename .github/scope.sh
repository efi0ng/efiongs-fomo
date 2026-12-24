#!/bin/sh
# What a change can reach, from the NUL-separated list of its changed paths ($1): prints `browser=`, `mac=` and `fresh=` lines (yes or no).
#   browser  the Monitor's page, its models or the browser tests
#   mac      a _darwin or _unix Go file (with any further _GOOS/_test suffix), the Mac build, go.mod/go.sum, or the check's workflow files
#   fresh    the check's workflow files: every test runs again (-count=1) instead of from Go's test cache
# The check's workflow files are check.yml, check-jobs.yml, trial.yml, the Go cache actions, this script and internal/testplan (what
# decides which packages run); full.yml is a run of its own that calls them.
# go.mod and go.sum need no entry for `fresh`: Go re-runs everything when they change.
set -u
list=$1
workflow='(\.github/(workflows/(check(-jobs)?|trial)\.yml|scope\.sh|actions/go-cache-(restore|save)/.*)|internal/testplan/.*)'
# grep exits 1 for no match and 2 for an error: only 1 is "no", an error fails the step (so scope, and with it `check`, fails).
has() {
  grep -Ezq "$1" "$list"
  case $? in 0) echo yes ;; 1) echo no ;; *) echo "scope.sh: grep failed" >&2; exit 2 ;; esac
}
browser=$(has '^(internal/monitor/window/page\.html|\.github/workflows/check(-jobs)?\.yml|(internal/monitor/model|browsertest)/.*)$') || exit 2
mac=$(has "^(.*_(darwin|unix)(_[a-z0-9]+)*\\.go|\\.github/workflows/mac-build\\.yml|go\\.(mod|sum)|$workflow)\$") || exit 2
fresh=$(has "^($workflow)\$") || exit 2
echo "browser=$browser"
echo "mac=$mac"
echo "fresh=$fresh"
