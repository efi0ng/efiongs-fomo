package main

import (
	"encoding/json"
	"os"
	"strconv"

	"github.com/efi0ng/efiongs-fomo/internal/sessionusage"
)

const (
	turnAsking  = "asking"
	turnOver    = "over"
	turnRunning = "running"
)

var claudeTurns = map[string]string{"idle": turnOver, "busy": turnRunning, "shell": turnRunning, "waiting": turnAsking}

// Claude Code: `sessions/*.json` hold what each session is doing; its usage is read by internal/sessionusage.

func claudeStatus(home string) (*reading, error) {
	sessions := glob(sessionusage.ClaudeRoot(home), "sessions", "*.json")
	transcripts := sessionusage.ClaudeTranscripts(home)
	if len(sessions) == 0 && len(transcripts) == 0 {
		return nil, nil
	}
	latest, err := maxMtime(append(append([]string{}, sessions...), transcripts...))
	if err != nil {
		return nil, err
	}
	read := &reading{mtime: latest, turn: claudeTurn(sessions)}
	read.usages, read.readable = sessionusage.ClaudeUsages(transcripts)
	return read, nil
}

// alive is whether the process exists; where there is no /proc nothing is known and every one is taken as alive.
func alive(pid any) bool {
	if info, err := os.Stat("/proc"); err != nil || !info.IsDir() {
		return true
	}
	name := ""
	switch p := pid.(type) {
	case float64:
		name = strconv.FormatFloat(p, 'f', -1, 64)
	case string:
		name = p
	default:
		return false
	}
	_, err := os.Stat("/proc/" + name)
	return err == nil
}

func claudeTurn(sessions []string) string {
	var newest float64
	status, found := "", false
	for _, path := range sessions {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var value any
		if json.Unmarshal(data, &value) != nil {
			continue
		}
		file := asMap(value)
		pid, hasPID := file["pid"]
		if !hasPID || !alive(pid) {
			continue
		}
		var at float64
		for _, key := range []string{"statusUpdatedAt", "updatedAt"} {
			if n, ok := file[key].(float64); ok && n != 0 {
				at = n
				break
			}
		}
		if !found || at > newest {
			newest, status, found = at, asString(file["status"]), true
		}
	}
	if !found {
		return ""
	}
	return claudeTurns[status]
}

// claudeSessions lists the sessions of the transcripts changed after since; known is `{owner session id: [message ids]}`.
func claudeSessions(home string, since float64, known map[string][]string) ([]sessionRead, []string, error) {
	found, present, err := sessionusage.ClaudeSessions(home, since, known)
	return sessionReads("claude", found), present, err
}
