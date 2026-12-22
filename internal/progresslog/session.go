package progresslog

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
)

// Unknown is the session, harness or model nobody told us.
const Unknown = "unknown"

// harnessVariables are the harnesses' own session ids, first set one wins.
var harnessVariables = []struct{ Variable, Harness string }{
	{"CLAUDE_CODE_SESSION_ID", "claude-code"},
	{"PI_SESSION_ID", "pi"},
	{"OPENCODE_SESSION_ID", "opencode"},
}

// Proc is one row of the process table.
type Proc struct {
	Parent int
	Name   string
	Start  string // when it began, in whatever form the system gives: it only has to differ from a later process of the same id
}

// ProcTable looks up a process; false when it is gone.
type ProcTable func(pid int) (Proc, bool)

// skipped are the programs that are never the session: shells and the programs that run a command for one, and this
// tool and its launcher (on Windows the launcher stays in the foreground above the tool, and each shell of one session is
// a new process).
var skipped = map[string]bool{
	"sh": true, "bash": true, "dash": true, "zsh": true, "fish": true, "ksh": true, "csh": true, "tcsh": true,
	"pwsh": true, "powershell": true, "cmd": true, "conhost": true, "login": true, "sudo": true, "env": true,
	"nohup": true, "timeout": true, "fomo": true, "progress": true,
}

func isSkipped(name string) bool {
	return skipped[strings.TrimSuffix(strings.ToLower(name), ".exe")]
}

// FallbackID is "proc-<hash>" of the first ancestor of pid that is not skipped, or "" when there is none: every command of
// one harness process gets the same id, whichever shell runs it. No transcript is read.
func FallbackID(table ProcTable, pid int) string {
	row, ok := table(pid)
	seen := map[int]bool{}
	for ok && row.Parent > 0 && !seen[row.Parent] {
		pid = row.Parent
		seen[pid] = true
		if row, ok = table(pid); ok && !isSkipped(row.Name) {
			sum := sha256.Sum256([]byte(strconv.Itoa(pid) + ":" + row.Start))
			return "proc-" + hex.EncodeToString(sum[:])[:12]
		}
	}
	return ""
}

// Identify is the session id and the harness: the first harness variable that is set, else the process fallback (harness
// "unknown"), else "unknown". table may be nil.
func Identify(getenv func(string) string, table ProcTable, pid int) (session, harness string) {
	for _, h := range harnessVariables {
		if v := getenv(h.Variable); v != "" {
			return v, h.Harness
		}
	}
	if table != nil {
		if id := FallbackID(table, pid); id != "" {
			return id, Unknown
		}
	}
	return Unknown, Unknown
}

// Model is PI's provider and model where set, else the one given, else "unknown".
func Model(getenv func(string) string, given string) string {
	if m := getenv("PI_MODEL"); m != "" {
		if p := getenv("PI_PROVIDER"); p != "" {
			return p + "/" + m
		}
		return m
	}
	if given != "" {
		return given
	}
	return Unknown
}
