#!/bin/sh
# Decides which language jobs of `check` have work: writes go=true|false and python=true|false to $GITHUB_OUTPUT.
# Usage: changed-paths.sh [<base-ref>]. With a base ref (a pull request), a language runs when a file under its folder
# (go: tools/, python: workflow/) or this workflow or script changed against the base; without one (a push to main), both run.
# The secret scan, the denylist scan and the hook tests never read this: they run on every pull request.
set -eu
out=${GITHUB_OUTPUT:-/dev/stdout}
if [ $# -eq 0 ]; then
	printf 'go=true\npython=true\n' >>"$out"
	exit 0
fi
files=$(git diff --name-only "$1" HEAD)
decide() {
	if printf '%s\n' "$files" | grep -Eq "^($2|\\.github/workflows/check\\.yml|\\.github/scripts/changed-paths\\.sh)"; then
		printf '%s=true\n' "$1" >>"$out"
	else
		printf '%s=false\n' "$1" >>"$out"
	fi
}
decide go 'tools/'
decide python 'workflow/'
