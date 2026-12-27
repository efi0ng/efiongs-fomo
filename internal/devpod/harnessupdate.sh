# Brings one harness of a pod to the pinned version, as the work user. The given variables: tools (the harnesses' folder),
# node (the folder of the image's node and npm), harness, package, want, and the limits in seconds, start (the registry's
# answer) and limit (the whole download). It ends with status 0 and at most one "note: " or "warning: " line.
#
# The new version is installed in a folder inside the package's own folder and takes its place by renaming a link over the
# harness's link, so a session starts the old one or the whole new one, wherever this is stopped. It is inside the package's
# folder because npm replaces only a link that leads there: a later `npm install -g` of the harness still works.
PATH=$tools/bin:$PATH
# a harness the pod lacks is not installed here: a session of it is refused later
command -v "$harness" >/dev/null 2>&1 || exit 0
# version PROGRAM: what it prints as its version; fails when the program exits unsuccessfully, whatever it printed
version() {
  local out
  out=$(timeout -s KILL 20 "$1" --version </dev/null 2>/dev/null) || return 1
  grep -oE '[0-9]+\.[0-9]+\.[0-9]+[0-9A-Za-z.+-]*' <<<"$out" | head -n 1
}
have=$(version "$harness")
kept() { echo "warning: $harness was not updated to the pinned $want, the pod keeps ${have:-the version it has}: $1"; exit 0; }
[ -n "$have" ] || kept "the pod's version cannot be read"
[ "$have" != "$want" ] || exit 0

dir=$tools/lib/node_modules/$package
[ -w "$dir" ] && [ -w "$tools/bin" ] && [ -L "$tools/bin/$harness" ] || kept "$tools holds no install of it that the work user can change"
new=$dir/.pinned/$want
cache=$(mktemp -d) || kept "no temporary folder"
switched=
trap 'cd /; rm -rf "$cache"; [ -n "$switched" ] || rm -rf "$new"' EXIT
cd "$cache" || kept "no temporary folder"
PATH=$node:$PATH
# bounded SECONDS COMMAND: at the limit the command's whole process group is killed, so nothing of it stays or can ignore it,
# and the status is 137. Not timeout(1): on GitHub's Ubuntu 26.04 runner it left the command's children running.
bounded() {
  local seconds=$1 pid watch status
  shift
  setsid "$@" </dev/null >"$cache/log" 2>&1 &
  pid=$!
  setsid bash -c "sleep $seconds; kill -KILL -- -$pid" </dev/null >/dev/null 2>&1 &
  watch=$!
  wait "$pid" 2>/dev/null
  status=$?
  # by pid too, for a command that ends before the watcher has its own group
  kill -KILL -- "-$watch" 2>/dev/null || kill -KILL "$watch" 2>/dev/null
  wait "$watch" 2>/dev/null
  return "$status"
}
failure() { # failure STATUS SECONDS WHAT
  [ "$1" != 137 ] || kept "$3 within $2 s"
  kept "npm failed: $(grep -E '^npm (error|ERR!)' "$cache/log" | head -n 2 | tr '\n' ' ')"
}
began=$SECONDS
[ "$start" -le "$limit" ] || start=$limit
bounded "$start" npm view --cache "$cache" "$package@$want" version || failure $? "$start" "the registry did not answer"
left=$((limit - (SECONDS - began)))
[ "$left" -gt 0 ] || kept "the download did not finish within $limit s"
rm -rf "$new"
bounded "$left" npm install -g --prefix "$new" --cache "$cache" --no-fund --no-audit "$package@$want" ||
  failure $? "$left" "the download did not finish"
got=$(version "$new/bin/$harness") || kept "the new version does not run (its --version fails)"
[ "$got" = "$want" ] || kept "the new version does not run (it prints ${got:-nothing})"

switch() { ln -sfn "$new/bin/$1" "$tools/bin/.$1.new" && mv -Tf "$tools/bin/.$1.new" "$tools/bin/$1"; }
switch "$harness" || kept "its link could not be replaced"
switched=1
# the package's other names (OpenCode's opencode2) follow
for file in "$new/bin/"*; do
  name=${file##*/}
  [ "$name" = "$harness" ] || [ ! -L "$tools/bin/$name" ] || switch "$name"
done
echo "note: $harness was updated from $have to the pinned $want"
