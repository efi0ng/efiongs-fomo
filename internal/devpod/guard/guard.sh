# Runs on a dev pod as root. The session is idle while no program the work user started is working, apart from the names in
# IGNORE (the harness, its servers, shells) and the look that `list` and `drop` run. Any other program restarts the clock
# only while it is working: new since the last step, not readable, or its CPU time has risen. A program blocked for good
# (a leftover background shell command) counts once, at its first step.
# Idle for IDLE_S with nothing unpushed (the look), it clears the lease marker, and the pod's watchdog removes the pod.
# Unpushed work, or a look that fails or runs out of time, leaves the pod.
#
# Its own look and status command run in turn with the idle check, never beside it, and both end within a time limit, with
# everything they started (timeout -k): so they never count as work. Each step decides the removal before it runs the status
# command or sends a report; the report is sent in the background, one at a time, through `cistore report` (CISTORE is its
# path; no CISTORE, or no job file, no report). The guard goes on after it clears the marker, and keeps reporting.
#
# USAGE (the project's usage command, run as the work user within STATUS_S like STATUS) is the pod's tokens by model. Its first
# line is sent through `cistore report` as a message of kind usage, apart from the report, only when it is one JSON object of
# kind usage within the 8 KB limit and differs from the last one sent; the command runs at the first step and then at most every
# USAGE_EVERY seconds, and once, sent whether changed or not, in the step that clears the marker. A run that fails, hangs or prints
# no such line sends nothing and holds nothing up; a send still running for the report does not stop it.
#
# NEEDS_CMD (the work user's `needs-you sync`, as words) is the pod's list of questions for the owner. Every NEEDS_EVERY
# seconds it runs in the background, never two at once and never waited for, through `cistore needs-you`: root's relay, the
# only one that reaches the broker, so the work user never holds the token. It is killed with what it started after NEEDS_S
# (it may wait up to 60 s to type an answer). While the last good run, at most three runs old, says a question is open, the
# pod is kept for NEEDS_KEEP_S instead of IDLE_S; when it says none is open, the idle clock starts again at that run. A run
# that fails or hangs counts as nothing: after three missed runs the idle rule is the only one.
#
# SPOOL (a folder the work user writes) is where the session leaves progress entries, one JSON file each (names start with a
# digit; dot names are files being written). Oldest first, the guard reads each as the work user (at most PROGRESS_MAX bytes),
# scans its text with gitleaks, replaces every secret found by [REDACTED] and sends the result through `cistore progress`; a
# sent file is deleted. Nothing is sent when the scan cannot run or its report cannot be read (no gitleaks, a failed run, a
# timeout): the file stays and is tried again. A file that is over the size (the text as sent, 16 KB), is no entry, or that the
# relay refuses (exit 3) moves to SPOOL/refused and never holds the pod. A secret found never moves a file: it is redacted. Files still unsent hold the lease marker for at most PROGRESS_HOLD_S after the pod would otherwise be idle, then the
# guard clears it anyway: entries still unsent then go with the pod. The report counts the unsent and the refused files and the secrets redacted.
# Settings come from the environment: IDLE_S, WORK_USER, REPOS, IGNORE, IGNORE_CHILDREN (words), CISTORE, STATUS, USAGE, USAGE_EVERY, NEEDS_CMD,
# NEEDS_EVERY, NEEDS_S and NEEDS_KEEP_S, SPOOL and GITLEAKS, and for tests DIR, TICK, PROC_DIR, WORK_UID, WORK_EXEC, LOOK_S, STATUS_S, REPORT_S,
# KILL_S and the cadences.
DIR=${DIR:-/var/lib/pod-pool}
TICK=${TICK:-30}
PROC_DIR=${PROC_DIR:-/proc}
LOOK_S=${LOOK_S:-60}
LOOK=${LOOK:-$DIR/look.sh}
STATUS_S=${STATUS_S:-20}
REPORT_S=${REPORT_S:-45} # a report that takes longer is given up; the next one goes at the next minute
KILL_S=${KILL_S:-2}      # after its time, a command is killed this much later, with its children
NEEDS_EVERY=${NEEDS_EVERY:-60}
NEEDS_S=${NEEDS_S:-120}
NEEDS_KEEP_S=${NEEDS_KEEP_S:-43200}
REPORT_EVERY=${REPORT_EVERY:-60}
USAGE_EVERY=${USAGE_EVERY:-600}
USAGE_MAX=8192 # a usage message has the report limit
GITLEAKS=${GITLEAKS:-gitleaks}
PROGRESS_MAX=${PROGRESS_MAX:-32768} # an entry's file: its text, JSON-escaped, and its key
PROGRESS_TEXT_MAX=${PROGRESS_TEXT_MAX:-16384} # the text as it is sent
PROGRESS_HOLD_S=${PROGRESS_HOLD_S:-1800}
PROGRESS_S=${PROGRESS_S:-60}        # one send; the scan has SCAN_S
SCAN_S=${SCAN_S:-20}
LOOK_IDLE_EVERY=${LOOK_IDLE_EVERY:-60}
LOOK_WORK_EVERY=${LOOK_WORK_EVERY:-300}
RDIR=${RDIR:-$DIR/dev-report} # root's: the job token, and what the guard keeps for its reports
REPORT_SH=${REPORT_SH:-$DIR/report.sh}
JOB_FILE=$RDIR/job
WORK_UID=${WORK_UID:-$(id -u "$WORK_USER" 2>/dev/null)}
MARKER=$DIR/lease
# What the work user's process becomes inside `cistore needs-you`, which runs it as its child.
if [ -z "$WORK_EXEC" ]; then WORK_EXEC='exec __AS_WORK__'; fi

now() { date +%s; }
nap() { sleep "$1"; }

# as_work COMMAND...: the command as the work user, with that user's home.
as_work() { __AS_WORK__; }

# children_cpu STAT-FILE: the CPU ticks the process's finished children used (cutime + cstime). The name field of
# /proc/PID/stat can hold spaces and brackets, so everything up to its last ")" is dropped first; the fields left start at
# the state.
children_cpu() {
  line=$(cat "$1" 2>/dev/null) || return 1
  set -- ${line##*) }
  [ -n "${15}" ] || return 1
  echo $((${14} + ${15}))
}

# program_cpu STAT-FILE: "START TICKS": the process's start time (field 22) and the CPU it and its finished children used
# (utime + stime + cutime + cstime, fields 14 to 17). The fields left after the name start at the state (field 3), so field
# N is word N-2. A stat with no start time is unreadable.
program_cpu() {
  line=$(cat "$1" 2>/dev/null) || return 1
  set -- ${line##*) }
  [ -n "${20}" ] || return 1
  echo "${20} $((${12} + ${13} + ${14} + ${15}))"
}

# in_look PID: the process is part of the look that `list` or `drop` runs over ssh, which is dev-pod's own and no work. Each
# ssh command is a login session of its own (the stat file's fourth field after the name), and the look's starts with its
# own name on the command line; a session's own git has the session's. Unsure is work.
in_look() {
  line=$(cat "$PROC_DIR/$1/stat" 2>/dev/null) || return 1
  set -- ${line##*) }
  [ -n "$4" ] && grep -q "__LOOK_NAME__" "$PROC_DIR/$4/cmdline" 2>/dev/null
}

# work_active: a program of the work user is working. The process list is /proc, which every container has; a zombie is not
# running; the names are the kernel's (at most 15 characters). A program on the ignore list is no work by itself, but a
# command it ran and waited for since the last look is: the CPU its finished children used has risen. A process that is
# new or gone is not a rise; nor is one of IGNORE_CHILDREN, a server that runs commands of its own with nobody working.
# Any other program is work when it is new (a PID and start time not seen at the last step), unreadable (unsure is work),
# or its CPU has risen since; a blocked one with flat CPU is not. Its record is kept apart from the ignored names'.
work_active() {
  busy=1 cpu_now= prog_now= seen=0
  for status in "$PROC_DIR"/[0-9]*/status; do
    [ -r "$status" ] || continue
    name= state= uid=
    while read -r key value _; do
      case $key in Name:) name=$value ;; State:) state=$value ;; Uid:) uid=$value ;; esac
    done <"$status"
    seen=1
    [ "$uid" = "$WORK_UID" ] || continue
    case $state in Z*) continue ;; esac
    pid=${status%/status}; pid=${pid##*/}
    case " $IGNORE " in
      *" $name "*)
        case " $IGNORE_CHILDREN " in *" $name "*) continue ;; esac
        ticks=$(children_cpu "${status%status}stat") || continue
        cpu_now="$cpu_now$pid $ticks
"
        before=$(printf '%s' "$cpu_before" | sed -n "s/^$pid //p")
        if [ -n "$before" ] && [ "$ticks" -gt "$before" ]; then busy=0; fi
        ;;
      *)
        in_look "$pid" && continue
        if ! rec=$(program_cpu "${status%status}stat"); then busy=0; continue; fi
        start=${rec% *} ticks=${rec#* }
        prog_now="$prog_now$pid $start $ticks
"
        before=$(printf '%s' "$prog_before" | sed -n "s/^$pid $start //p")
        if [ -z "$before" ] || [ "$ticks" -gt "$before" ]; then busy=0; fi
        ;;
    esac
  done
  cpu_before=$cpu_now prog_before=$prog_now
  [ "$seen" = 1 ] || return 0 # no process can be read at all: not "idle"
  return $busy
}

# look: runs the look at unpushed work as the work user; the exit status is the look's, what it printed is in $RDIR/look.out.
# 0: nothing is unpushed; 1: unpushed work (or a git failure the look names); anything else: it ran out of time or failed.
look() { as_work timeout -k "$KILL_S" "$LOOK_S" sh -c "$(cat "$LOOK")" look $REPOS >"$RDIR/look.out" 2>/dev/null </dev/null; }

# look_now: look and keep what it found: unpushed is true, false or null (it could not tell: never "pushed").
look_now() {
  look
  case $? in
    0) unpushed=false ;;
    1) unpushed=true ;;
    *) unpushed=null ;;
  esac
  last_look=$t
  if [ "$unpushed" = true ]; then head -c 4096 "$RDIR/look.out" | head -n 10 >"$RDIR/detail"; else : >"$RDIR/detail"; fi
  if [ -z "$working" ]; then idle_looked=1; fi
}

# run_status: the project's status command as the work user, within STATUS_S; its first line is kept when it succeeded.
run_status() {
  : >"$RDIR/status.out"
  [ -n "$STATUS" ] || return 0
  if as_work timeout -k "$KILL_S" "$STATUS_S" bash -c 'cd "$HOME" || exit 1; eval "$1"' status "$STATUS" >"$RDIR/status.raw" 2>/dev/null </dev/null; then
    head -c 4096 "$RDIR/status.raw" | head -n 1 >"$RDIR/status.out"
  fi
}

# report_running: the last report is still being sent (its deadline has not come).
report_running() { [ -f "$RDIR/busy" ] && [ "$(cat "$RDIR/busy" 2>/dev/null)" -gt "$t" ] 2>/dev/null; }

# report_step: every REPORT_EVERY seconds, build the report and send it in the background, never two at once and never
# waited for.
report_step() {
  if [ -z "$CISTORE" ] || [ ! -x "$CISTORE" ] || [ ! -f "$JOB_FILE" ]; then
    [ -n "$noted" ] || { echo "not reporting: no cistore or no job file"; noted=1; }
    return 0
  fi
  if [ -n "$last_report" ] && [ $((t - last_report)) -lt "$REPORT_EVERY" ]; then return 0; fi
  report_running && return 0
  last_report=$t
  run_status
  if [ -n "$working" ]; then state=working idle_for=0; else state=idle idle_for=$((t - last_busy)); fi
  goes_in=null
  if [ -z "$working" ] && [ "$unpushed" = false ]; then
    goes_in=$((limit - idle_for)); [ "$goes_in" -ge 0 ] || goes_in=0
  fi
  removing=false; [ -z "$cleared" ] || removing=true
  if ! OUT=$RDIR/report.json STATE=$state IDLE_FOR=$idle_for UNPUSHED=$unpushed GOES_IN=$goes_in REMOVING=$removing EVERY_S=$REPORT_EVERY \
    DETAIL_FILE=$RDIR/detail STATUS_FILE=$RDIR/status.out PROGRESS_UNSENT=${SPOOL:+$unsent} PROGRESS_REFUSED=${SPOOL:+$refused} PROGRESS_REDACTED=${SPOOL:+$(cat "$RDIR/progress.redacted" 2>/dev/null || echo 0)} timeout -k "$KILL_S" 10 sh "$REPORT_SH" >/dev/null 2>&1 </dev/null; then
    [ -n "$noted_build" ] || { echo "not reporting: the report could not be built (jq missing?)"; noted_build=1; }
    return 0
  fi
  echo $((t + REPORT_S + 10)) >"$RDIR/busy"
  (CISTORE_JOB_FILE=$JOB_FILE timeout -k "$KILL_S" "$REPORT_S" "$CISTORE" report "$RDIR/report.json"; rm -f "$RDIR/busy") >/dev/null 2>&1 </dev/null &
}

# usage_run: the usage command as the work user, within STATUS_S; leaves its first line in $RDIR/usage.next, compacted, when that
# is one JSON object of kind usage within USAGE_MAX bytes. Returns 1 otherwise.
usage_run() {
  rm -f "$RDIR/usage.next"
  as_work timeout -k "$KILL_S" "$STATUS_S" bash -c 'cd "$HOME" || exit 1; eval "$1"' usage "$USAGE" >"$RDIR/usage.raw" 2>/dev/null </dev/null || return 1
  head -c $((USAGE_MAX + 1)) "$RDIR/usage.raw" | head -n 1 | tr -d '\n' >"$RDIR/usage.line"
  [ "$(wc -c <"$RDIR/usage.line")" -le "$USAGE_MAX" ] || return 1
  jq -sc 'if length == 1 and (.[0] | type == "object") and .[0].kind == "usage" then .[0] else empty end' <"$RDIR/usage.line" >"$RDIR/usage.next" 2>/dev/null || return 1
  [ -s "$RDIR/usage.next" ] && [ "$(wc -c <"$RDIR/usage.next")" -le "$USAGE_MAX" ]
}

# usage_step: runs the usage command when it is due and sends what it printed in the background. Each send has its own file
# and marker (TAG), so the removing send never waits for another. $RDIR/usage.sent is the last one sent.
usage_step() {
  [ -n "$USAGE" ] && [ -n "$CISTORE" ] && [ -x "$CISTORE" ] && [ -f "$JOB_FILE" ] || return 0
  tag=due
  if [ -n "$cleared" ]; then
    [ -z "$usage_final" ] || return 0
    usage_final=1 tag=final
  elif [ -n "$last_usage" ] && [ $((t - last_usage)) -lt "$USAGE_EVERY" ]; then
    return 0
  fi
  last_usage=$t
  usage_run || return 0
  if [ "$tag" = due ] && cmp -s "$RDIR/usage.next" "$RDIR/usage.sent"; then return 0; fi
  mv "$RDIR/usage.next" "$RDIR/usage.$tag.json"
  echo $((t + REPORT_S + KILL_S)) >"$RDIR/usage.$tag.busy"
  (CISTORE_JOB_FILE=$JOB_FILE timeout -k "$KILL_S" "$REPORT_S" "$CISTORE" report "$RDIR/usage.$tag.json" && cp "$RDIR/usage.$tag.json" "$RDIR/usage.sent"
    rm -f "$RDIR/usage.$tag.busy") >/dev/null 2>&1 </dev/null &
}

# needs_state: whether the pod keeps a question for the owner: the last good run is recent and the last list it sent held
# one. needs_open is 1 then; $limit is the idle time that removes the pod. A question answered (a good run that sees the list
# empty) starts the idle clock again; a run that stopped working does not.
needs_state() {
  limit=$IDLE_S
  [ -n "$NEEDS_CMD" ] || return 0
  needs_fresh= needs_open=
  ok=$(cat "$RDIR/needs.ok" 2>/dev/null)
  if [ -n "$ok" ] && [ $((t - ok)) -le $((NEEDS_EVERY * 3)) ]; then
    needs_fresh=1
    n=$(cat "$RDIR/needs.open" 2>/dev/null)
    if [ "$n" -gt 0 ] 2>/dev/null; then needs_open=1; fi
  fi
  if [ -n "$needs_was_open" ] && [ -z "$needs_open" ] && [ -n "$needs_fresh" ]; then last_busy=$t; fi
  needs_was_open=$needs_open
  if [ -n "$needs_open" ] && [ "$NEEDS_KEEP_S" -gt "$limit" ]; then limit=$NEEDS_KEEP_S; fi
}

needs_running() { [ -f "$RDIR/needs.busy" ] && [ "$(cat "$RDIR/needs.busy" 2>/dev/null)" -gt "$t" ] 2>/dev/null; }

# needs_step: start the run when it is due. The run is stamped good (needs.ok) only by a zero exit status.
needs_step() {
  [ -n "$NEEDS_CMD" ] && [ -n "$CISTORE" ] && [ -x "$CISTORE" ] && [ -f "$JOB_FILE" ] || return 0
  if [ -n "$last_needs" ] && [ $((t - last_needs)) -lt "$NEEDS_EVERY" ]; then return 0; fi
  needs_running && return 0
  last_needs=$t
  echo $((t + NEEDS_S + KILL_S + 10)) >"$RDIR/needs.busy"
  (WORK_USER=$WORK_USER CISTORE_JOB_FILE=$JOB_FILE timeout -k "$KILL_S" "$NEEDS_S" "$CISTORE" needs-you --open-file "$RDIR/needs.open" -- \
    sh -c "$WORK_EXEC" needs-you-as-work $NEEDS_CMD >/dev/null 2>"$RDIR/needs.err" </dev/null && echo "$t" >"$RDIR/needs.ok"
    rm -f "$RDIR/needs.busy") >/dev/null 2>&1 </dev/null &
}

# files_in DIR: how many entry files wait there (regular files, not links; a name that starts with a digit).
files_in() {
  n=0
  for f in "$1"/[0-9]*; do
    if [ -f "$f" ] && [ ! -L "$f" ]; then n=$((n + 1)); fi
  done
  echo "$n"
}

# progress_state: the counts the report shows; files still unsent push the removal back by PROGRESS_HOLD_S (the limit that
# needs_state set), so a note written in the last minute of the session has time to go.
progress_state() {
  [ -n "$SPOOL" ] || return 0
  unsent=$(files_in "$SPOOL")
  refused=$(files_in "$SPOOL/refused")
  if [ "$unsent" -gt 0 ]; then limit=$((limit + PROGRESS_HOLD_S)); fi
}

# refuse FILE: moves the file to SPOOL/refused, as the work user (the folder is the work user's).
refuse() { as_work sh -c 'mkdir -p "$1/refused" && mv "$2" "$1/refused/"' refuse "$SPOOL" "$1"; }

progress_running() { [ -f "$RDIR/progress.busy" ] && [ "$(cat "$RDIR/progress.busy" 2>/dev/null)" -gt "$(now)" ] 2>/dev/null; }

# redact_entry: reads the entry in $cur and scans its decoded text with gitleaks (without --redact: the findings' own secrets are
# what is replaced). Every occurrence of a finding's secret in the text becomes [REDACTED], and the entry, re-encoded as the same
# {"key","text"}, replaces $cur; the number of findings is added to $RDIR/progress.redacted. Neither the scanner's report nor
# what it found is printed or kept beyond this call. Returns 0 (entry ready to send), 1 (the scan cannot say: stop, keep the
# file) or 2 (not an entry, or its text is over PROGRESS_TEXT_MAX as it will be sent: set it aside).
redact_entry() {
  jq -j '.text | select(type == "string")' <"$cur" >"$RDIR/progress.text" 2>/dev/null || return 2
  timeout -k "$KILL_S" "$SCAN_S" "$GITLEAKS" stdin --no-banner --report-format json --report-path - --exit-code 2 <"$RDIR/progress.text" >"$RDIR/progress.scan" 2>/dev/null
  rc=$?
  case $rc in
    0) found=0 ;;
    2) found=$(jq 'if type == "array" then length else error end' <"$RDIR/progress.scan" 2>/dev/null) || return 1 ;;
    *) return 1 ;;
  esac
  if [ "$found" -gt 0 ]; then
    jq -c --slurpfile r "$RDIR/progress.scan" '.text |= reduce ($r[0][].Secret | select(type == "string" and length > 0)) as $s (.; split($s) | join("[REDACTED]"))' \
      <"$cur" >"$RDIR/progress.out" 2>/dev/null || return 1
    mv "$RDIR/progress.out" "$cur"
    echo $(($(cat "$RDIR/progress.redacted" 2>/dev/null || echo 0) + found)) >"$RDIR/progress.redacted"
  fi
  [ "$(jq -j '.text' <"$cur" 2>/dev/null | wc -c)" -le "$PROGRESS_TEXT_MAX" ] || return 2
}

# progress_send: each file in turn, oldest first (the names start with a UTC time). The file is copied (as the work user, so
# only what that user can read) and the copy is what is scanned, redacted and sent: the bytes sent are the bytes scanned. A
# scan that cannot say stops the run: the file and those after it wait for the next one.
progress_send() {
  cur=$RDIR/progress.cur
  for f in "$SPOOL"/[0-9]*.json; do
    { [ -f "$f" ] && [ ! -L "$f" ]; } || continue
    echo $(($(now) + PROGRESS_S + SCAN_S + 3 * KILL_S + 10)) >"$RDIR/progress.busy"
    as_work sh -c 'head -c "$1" <"$2"' copy $((PROGRESS_MAX + 1)) "$f" >"$cur" 2>/dev/null || continue
    if [ "$(wc -c <"$cur")" -gt "$PROGRESS_MAX" ]; then refuse "$f"; continue; fi
    redact_entry
    case $? in 0) ;; 2) refuse "$f"; continue ;; *) break ;; esac
    CISTORE_JOB_FILE=$JOB_FILE timeout -k "$KILL_S" "$PROGRESS_S" "$CISTORE" progress "$cur" >/dev/null 2>&1
    case $? in 0) as_work rm -f "$f" ;; 3) refuse "$f" ;; *) break ;; esac
  done
  rm -f "$cur" "$RDIR/progress.text" "$RDIR/progress.scan" "$RDIR/progress.out" "$RDIR/progress.busy"
}

# progress_step: starts a send in the background when files wait, never two at once and never waited for.
progress_step() {
  [ -n "$SPOOL" ] && [ "$unsent" -gt 0 ] && [ -n "$CISTORE" ] && [ -x "$CISTORE" ] && [ -f "$JOB_FILE" ] || return 0
  progress_running && return 0
  echo $(($(now) + PROGRESS_S + SCAN_S + 3 * KILL_S + 10)) >"$RDIR/progress.busy"
  (progress_send) >/dev/null 2>&1 </dev/null &
}

# guard_step: one look at the session. The clock restarts at any work; the marker is cleared (once) after the whole idle
# time with a look, taken in that very step, that found nothing unpushed. The look runs every LOOK_IDLE_EVERY seconds while idle
# (at once when the session has just gone idle), every LOOK_WORK_EVERY while working.
guard_step() {
  t=$(now)
  [ -d "$RDIR" ] || (umask 077; mkdir -p "$RDIR")
  unpushed=${unpushed:-null}
  if work_active; then last_busy=$t working=1 idle_looked=; else working=; fi
  # What `list` reads (see probe): the state of this step and when it was made.
  if [ -n "$working" ]; then echo "working $t" >"$RDIR/state"; else echo "idle $t" >"$RDIR/state"; fi
  needs_state
  progress_state
  every=$LOOK_IDLE_EVERY; [ -z "$working" ] || every=$LOOK_WORK_EVERY
  due=
  if [ -z "$last_look" ] || [ $((t - last_look)) -ge "$every" ] || { [ -z "$working" ] && [ -z "$idle_looked" ]; }; then due=1; fi
  # The removal never rests on an older look: a harness saves files inside a program that is on the ignore list.
  if [ -z "$cleared" ] && [ -z "$working" ] && [ $((t - last_busy)) -ge "$limit" ]; then due=1; fi
  [ -z "$due" ] || look_now
  if [ -z "$cleared" ] && [ -z "$working" ] && [ $((t - last_busy)) -ge "$limit" ] && [ "$last_look" = "$t" ] && [ "$unpushed" = false ]; then
    rm -f "$MARKER"
    cleared=1
  fi
  needs_step
  progress_step
  report_step
  usage_step
}

# probe: what `list` prints: the guard's own state when its last step is at most STATE_S old; nothing ("can't tell") when
# it is older; with no state file (an older guard) the one-shot check, which counts every program as new.
probe() {
  if [ -f "$RDIR/state" ]; then
    read -r state stamp <"$RDIR/state"
    case $stamp in '' | *[!0-9]*) return 0 ;; esac
    [ $(($(now) - stamp)) -le "${STATE_S:-180}" ] && echo "$state"
    return 0
  fi
  if work_active; then echo working; else echo idle; fi
}

main() {
  last_busy=$(now)
  cpu_before= prog_before=
  cleared=
  while :; do
    guard_step
    nap "$TICK"
  done
}

[ -n "$GUARD_SOURCED" ] || main
