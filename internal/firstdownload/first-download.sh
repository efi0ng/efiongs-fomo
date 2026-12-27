#!/bin/sh
# The Factory's first download, for a checkout with no .fomo-bin/fomo. Save it to a file, then run the file, so a failed
# download fails the caller:
#
#   curl -fsSL https://github.com/efi0ng/efiongs-fomo/releases/latest/download/first-download.sh -o first-download.sh
#   sh first-download.sh [CHECKOUT]
#
# It fetches `fomo` of the newest suite release, refuses it unless its sha256 is the one in that release's manifest.json,
# and runs `fomo fomo-agents install [CHECKOUT]`, which places .fomo/ and .fomo-bin/fomo. With no CHECKOUT that is the
# git top level of the current folder; a checkout with no .git has to be named.
set -eu
releases=https://github.com/efi0ng/efiongs-fomo/releases

case "$(uname -s)-$(uname -m)" in
Linux-x86_64) key=linux-amd64 program=fomo ;;
Darwin-arm64) key=darwin-arm64 program=fomo ;;
MINGW*-x86_64 | MSYS*-x86_64) key=windows-amd64 program=fomo.exe ;;
*)
    echo "first-download: no fomo for $(uname -sm)" >&2
    exit 2
    ;;
esac

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/bin"
curl -fsSL "$releases/latest/download/manifest.json" -o "$work/manifest.json"
suite=$(awk -F'"' '/^  "suite"/{print $4}' "$work/manifest.json")
# The name and sha256 of fomo's file for this machine, from the manifest's own layout (two-space indent, a key a line).
found=$(awk -v k="\"$key\"" '/^    "fomo": \{/{t=1;next} t&&/^    "/{t=0} t&&index($0,k)&&/\{/{f=1;next} f&&/"name"/{split($0,a,"\"");n=a[4]} f&&/"sha256"/{split($0,a,"\"");print n,a[4];exit}' "$work/manifest.json")
name=${found% *}
want=${found#* }
if [ -z "$found" ] || [ "$name" = "$found" ]; then
    echo "first-download: suite $suite has no fomo for $key" >&2
    exit 2
fi
curl -fsSL "$releases/download/$suite/$name" -o "$work/bin/$program"
got=$( (sha256sum "$work/bin/$program" 2>/dev/null || shasum -a 256 "$work/bin/$program") | cut -d' ' -f1)
if [ "$got" != "$want" ]; then
    echo "first-download: refused $name: its sha256 is $got, the manifest says $want" >&2
    exit 2
fi
chmod +x "$work/bin/$program"
"$work/bin/$program" fomo-agents install "$@"
