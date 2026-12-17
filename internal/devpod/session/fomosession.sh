#!/bin/sh
# fomo-session HARNESS [--product NAME=DIR]... [--cwd DIR] [--progress-token FILE] [--prompt-file FILE]
# One agent session, with each product's session hooks around it. Placed on a pod or a target by dev-pod.
#   --product    a product's clone (NAME is repo:root, DIR the clone on this machine); repeatable, in the order the hooks run.
#                Without one, the clone this launcher was placed for.
#   --cwd        where the harness starts (default: the first product's clone)
#   --progress-token  a file the session's progress reporting reads: exported as FOMO_PROGRESS_TOKEN_FILE
#   --prompt-file     the first prompt (default: ~/.fomo/session-prompt.txt, where dev-pod puts it on a pod)
#   ~/.fomo/session-harness   written here: the harness that runs, for a status line to read
# The hooks are the [account] table of each product's factory.toml, read through `fomo-agents hook`: each runs as its own
# process in the product's clone with FOMO_PLACE (pod or target), session_before in the products' order before the harness and
# session_after in the reverse order once after it, however it ends. A failing hook warns and the session goes on.
clone=__CLONE__
model_file=__MODEL_FILE__
tools=__TOOLS_DIR__
place=__PLACE__
path_first=__PATH_FIRST__
prompt_file=$HOME/.fomo/session-prompt.txt

say() { printf 'fomo-session: %s\n' "$*" >&2; }

harness=${1:-}
case $harness in claude|pi|opencode) ;; *) say "unknown harness '$harness' (claude, pi or opencode)"; exit 2 ;; esac
shift
# Products are kept one to a line, "NAME=DIR", in the order given and in reverse.
nl='
'
products=; reversed=; cwd=; token=
while [ $# -gt 0 ]; do
  [ $# -ge 2 ] || { say "$1 needs a value"; exit 2; }
  case $1 in
    --product) case $2 in *=*) ;; *) say "--product takes NAME=DIR, not '$2'"; exit 2 ;; esac
      products=$products$2$nl; reversed=$2$nl$reversed ;;
    --cwd) cwd=$2 ;;
    --progress-token) token=$2 ;;
    --prompt-file) prompt_file=$2 ;;
    *) say "unknown option $1"; exit 2 ;;
  esac
  shift 2
done
if [ -z "$products" ]; then
  [ -n "$clone" ] || { say "no product: give --product NAME=DIR"; exit 2; }
  products="=$clone$nl"; reversed=$products
fi
[ -n "$cwd" ] || { cwd=${products%%"$nl"*}; cwd=${cwd#*=}; }
cd "$cwd" 2>/dev/null || { say "the folder $cwd does not exist"; exit 1; }
# The pinned harnesses first, so an updated one is the one that starts.
[ -n "$tools" ] && [ -d "$tools/bin" ] && PATH=$tools/bin:$PATH
if [ -n "$path_first" ]; then
  while IFS= read -r dir; do [ -n "$dir" ] && PATH=$dir:$PATH; done <<PATHS
$path_first
PATHS
fi
export PATH
[ -z "$token" ] || { FOMO_PROGRESS_TOKEN_FILE=$token; export FOMO_PROGRESS_TOKEN_FILE; }
command -v fomo-agents >/dev/null 2>&1 || { say "fomo-agents is not on the PATH"; exit 1; }
[ -r "$prompt_file" ] || { say "no first prompt at $prompt_file"; exit 1; }
# How an agent asks the owner: the placed skill's file, appended to the system prompt.
format=.fomo/skills/efiongs-fomo-linear/references/needs-you-format.md
[ -r "$format" ] || { say "$format is missing from $cwd: place it with: fomo-agents install"; exit 1; }
prompt=$(cat "$prompt_file")

# The model file's KEY=VALUE lines, into the environment of the one subshell that runs the harness. Nothing is sourced:
# a value is never run, and no hook sees it.
load_model() {
  [ -n "$model_file" ] && [ -r "$model_file" ] || return 0
  while IFS= read -r line || [ -n "$line" ]; do
    case $line in [A-Za-z_]*=*) export "$line" ;; esac
  done < "$model_file"
}

if [ "$harness" = opencode ]; then
  # Without its model list OpenCode quietly takes another model: stop when the list lacks the one factory.toml names
  # (written without a ":level" suffix, which the list does not show).
  model=$(fomo-agents model opencode) || exit 1
  model=${model%%:*}
  if [ -n "$model" ]; then
    (load_model; opencode models --standalone) | grep -Fx "$model" >/dev/null || { say "OpenCode does not list $model"; exit 1; }
  fi
fi

run_harness() {
  load_model
  case $harness in
    # --disallowedTools takes a list: with the "=" it cannot swallow the prompt.
    claude) exec fomo-agents run claude -- --permission-mode auto --append-system-prompt "$(cat "$format")" --disallowedTools=AskUserQuestion "$prompt" ;;
    pi) exec fomo-agents run pi -- --approve --append-system-prompt "$(cat "$format")" "$prompt" ;;
    opencode) exec fomo-agents run opencode -- --standalone --prompt "$prompt" ;;
  esac
}

# hook NAME DIR LABEL: DIR's session hook, run in DIR. LABEL names the product in a warning.
hook() {
  of=; [ -z "$3" ] || of=" of $3"
  [ -d "$2" ] || { say "warning: the clone $2 does not exist, so the $1 hook$of did not run"; return 0; }
  cmd=$(cd "$2" && fomo-agents hook "$1" --config "$2/factory.toml") || { say "warning: the $1 hook$of could not be read; the session goes on"; return 0; }
  [ -n "$cmd" ] || return 0
  (cd "$2" && FOMO_PLACE=$place; export FOMO_PLACE; exec sh -c "$cmd") </dev/null
  rc=$?
  [ "$rc" -eq 0 ] || say "warning: the $1 hook$of failed (exit $rc); the session goes on"
  return 0
}

# hooks NAME LIST: the hook of each "NAME=DIR" line of LIST.
hooks() {
  while IFS= read -r entry; do
    [ -n "$entry" ] && hook "$1" "${entry#*=}" "${entry%%=*}"
  done <<HOOKS
$2
HOOKS
}

ended=
child=
finish() {
  [ -z "$ended" ] || return 0
  ended=1
  hooks session_after "$reversed"
}

# A closed tab or a dropped ssh (HUP), a stop (TERM) or an interrupt (INT) of the launcher: the harness is told, and once it
# has ended session_after still runs, once.
stopped() {
  trap '' HUP INT TERM
  if [ -n "$child" ]; then
    kill -s "$1" "$child" 2>/dev/null
    wait "$child" 2>/dev/null
  fi
  finish
  exit "$2"
}
trap 'stopped HUP 129' HUP
trap 'stopped TERM 130' INT # a background job ignores INT: the harness is stopped with TERM
trap 'stopped TERM 143' TERM

mkdir -p "$HOME/.fomo" && printf '%s\n' "$harness" > "$HOME/.fomo/session-harness" || say "warning: the harness file could not be written"
hooks session_before "$products"
# The harness runs in the background so a signal reaches this script at once; its input is this script's.
exec 3<&0
(run_harness) <&3 &
child=$!
wait "$child"
status=$?
child=
finish
exit "$status"
