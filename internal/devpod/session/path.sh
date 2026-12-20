tools=__TOOLS_DIR__
path_first=__PATH_FIRST__
tools_first=__TOOLS_FIRST__
# path_first: the last folder listed ends up first on the path.
if [ -n "$path_first" ]; then
  while IFS= read -r dir; do [ -n "$dir" ] && PATH=$dir:$PATH; done <<PATHS
$path_first
PATHS
fi
# The pinned harnesses before every path_first folder, so an updated or an account's own one never wins over them: the image's
# tools folder, then tools_first (an account's folders, the first listed first).
[ -n "$tools" ] && [ -d "$tools/bin" ] && PATH=$tools/bin:$PATH
if [ -n "$tools_first" ]; then
  pinned=
  while IFS= read -r dir; do [ -n "$dir" ] && pinned=$pinned$dir:; done <<PINNED
$tools_first
PINNED
  PATH=$pinned$PATH
fi
export PATH
