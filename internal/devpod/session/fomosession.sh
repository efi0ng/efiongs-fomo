#!/bin/sh
# fomo-session HARNESS: one agent session in the clone, with the product's session hooks around it. Placed on a pod by dev-pod.
#   ~/.fomo/session-prompt.txt   the first prompt (dev-pod puts it there)
#   ~/.fomo/session-harness      written here: the harness that runs, for a status line to read
# The hooks are the [account] table of the clone's factory.toml, read through `fomo-agents hook`: each runs as its own process
# with FOMO_PLACE=pod, session_before before the harness and session_after once after it, however it ends. A failing hook warns.
clone=__CLONE__
model_file=__MODEL_FILE__
tools=__TOOLS_DIR__
prompt_file=$HOME/.fomo/session-prompt.txt

say() { printf 'fomo-session: %s\n' "$*" >&2; }

harness=${1:-}
case $harness in claude|pi|opencode) ;; *) say "unknown harness '$harness' (claude, pi or opencode)"; exit 2 ;; esac
cd "$clone" 2>/dev/null || { say "the clone $clone does not exist"; exit 1; }
# The pinned harnesses (the image's tools folder) first, so an updated one is the one that starts.
[ -d "$tools/bin" ] && PATH=$tools/bin:$PATH
export PATH
command -v fomo-agents >/dev/null 2>&1 || { say "fomo-agents is not on the PATH"; exit 1; }
[ -r "$prompt_file" ] || { say "no first prompt at $prompt_file"; exit 1; }
# How an agent asks the owner: the placed skill's file, appended to the system prompt.
format=.fomo/skills/efiongs-fomo-linear/references/needs-you-format.md
[ -r "$format" ] || { say "$format is missing from the checkout: place it with: fomo-agents install"; exit 1; }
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
  model=$(fomo-agents model opencode --config "$clone/factory.toml") || exit 1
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

hook() {
  cmd=$(fomo-agents hook "$1" --config "$clone/factory.toml") || { say "warning: the $1 hook could not be read; the session goes on"; return 0; }
  [ -n "$cmd" ] || return 0
  (FOMO_PLACE=pod; export FOMO_PLACE; exec sh -c "$cmd") </dev/null
  rc=$?
  [ "$rc" -eq 0 ] || say "warning: the $1 hook failed (exit $rc); the session goes on"
  return 0
}

ended=
child=
finish() {
  [ -z "$ended" ] || return 0
  ended=1
  hook session_after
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
hook session_before
# The harness runs in the background so a signal reaches this script at once; its input is this script's.
exec 3<&0
(run_harness) <&3 &
child=$!
wait "$child"
status=$?
child=
finish
exit "$status"
