package main

import (
	"database/sql"
	"encoding/json"
	"os"

	"github.com/efi0ng/efiongs-fomo/internal/prices"
	"github.com/efi0ng/efiongs-fomo/internal/sessionusage"
)

// OpenCode 2: its usage is read by internal/sessionusage; what a session is doing comes from the same database here.

var opencodeMessages = map[string]bool{"user": true, "assistant": true, "synthetic": true, "idle": true}

func opencodePath(home string) string {
	return sessionusage.OpenCodeDB(sessionusage.OpenCodeDataDir(home))
}

func opencodeStatus(home string) (*reading, error) {
	dir := sessionusage.OpenCodeDataDir(home)
	path := sessionusage.OpenCodeDB(dir)
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return nil, nil
	}
	latest, err := mtime(path)
	if err != nil {
		return nil, err
	}
	if o, err := sessionusage.OpenOpenCode(dir); err == nil {
		defer o.Close()
		if current, err := opencodeCurrent(o); err == nil {
			current.mtime = latest
			return current, nil
		}
	}
	return &reading{mtime: latest, readable: sessionusage.OpenCodeUnused(dir), usages: []prices.Message{}}, nil
}

// opencodeCurrent reads the usage and, from `session_message` rows, the turn: it ends with an `idle` message, also after
// a refused permission or a failed model call; a question is a `question` tool part not yet completed. A row that is
// not a JSON object leaves the cost unknown, a newest message of another type the turn.
func opencodeCurrent(o *sessionusage.OpenCode) (*reading, error) {
	usages, readable, err := o.Usages()
	if err != nil {
		return nil, err
	}
	if !readable {
		return &reading{}, nil // a row that cannot be read: the cost and the turn are unknown
	}
	read := &reading{readable: true, usages: usages}
	db := o.DB()
	var session, data any
	var kind string
	err = db.QueryRow("select session_id, type, data from session_message order by time_created desc, seq desc limit 1").Scan(&session, &kind, &data)
	if err == sql.ErrNoRows || err == nil && !opencodeMessages[kind] {
		return read, nil
	}
	if err != nil {
		return nil, err
	}
	if kind == "idle" {
		read.turn = turnOver
		read.stopped = opencodeStopped(jsonObject(data))
		return read, nil
	}
	parts, err := db.Query("select data from session_part where session_id=? and type='tool' order by time_created desc limit 20", session)
	if err != nil {
		return nil, err
	}
	defer parts.Close()
	read.turn = turnRunning
	for parts.Next() {
		var text any
		if err := parts.Scan(&text); err != nil {
			return nil, err
		}
		part := jsonObject(text)
		if state := asMap(part["state"]); part["name"] == "question" && (state["status"] == "pending" || state["status"] == "running") {
			read.turn = turnAsking
		}
	}
	return read, parts.Err()
}

// opencodeStopped: an `idle` row of a failed turn carries `error{type, message, status, response{body}}`: a bad
// token is `provider.auth`, 401.
func opencodeStopped(idle map[string]any) string {
	failure := asMap(idle["error"])
	if idle["outcome"] != "failed" || failure == nil {
		return ""
	}
	text, _ := json.Marshal(failure)
	return stoppedBy(string(text), failure["status"], asString(failure["type"]))
}

// opencodeSessions lists the top-level sessions changed after since; the database unreadable gives one entry with
// null costs.
func opencodeSessions(home string, since float64) ([]sessionRead, []string, error) {
	found, present, err := sessionusage.OpenCodeSessions(sessionusage.OpenCodeDataDir(home), since)
	if err != nil {
		return []sessionRead{{harness: "opencode"}}, nil, nil
	}
	return sessionReads("opencode", found), present, nil
}
