#!/bin/sh
# What a change can reach, from the NUL-separated list of its changed paths ($1): prints `browser=`, `mac=` and `fresh=` lines (yes or no).
#   browser  the Monitor's page, its models or the browser tests
#   mac      a _darwin or _unix Go file (with any further _GOOS/_test suffix), the Mac build, go.mod/go.sum, or the check's workflow files
#   fresh    the check's workflow files: every test runs again (-count=1) instead of from Go's test cache
# The check's workflow files are check.yml, check-jobs.yml and the Go cache actions; full.yml is a run of its own that calls them.
# go.mod and go.sum need no entry for `fresh`: Go re-runs everything when they change.
set -u
list=$1
workflow='\.github/(workflows/check(-jobs)?\.yml|actions/go-cache-(restore|save)/.*)'
has() { grep -Ezq "$1" "$list" && echo yes || echo no; }
echo "browser=$(has '^(internal/monitor/window/page\.html|\.github/workflows/check(-jobs)?\.yml|(internal/monitor/model|browsertest)/.*)$')"
echo "mac=$(has "^(.*_(darwin|unix)(_[a-z0-9]+)*\\.go|\\.github/workflows/mac-build\\.yml|go\\.(mod|sum)|$workflow)\$")"
echo "fresh=$(has "^($workflow)\$")"
