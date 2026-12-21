package main

import (
	"github.com/efi0ng/efiongs-fomo/internal/prices"

	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	_ "modernc.org/sqlite" // pure Go, no cgo: the tool builds for Windows, Mac and Linux alike
)

// OpenCode 2: its SQLite database. Opened read-only through a URI; on a live WAL database SQLite reads the `-wal` and
// may update the `-shm` index (never the data), and where there is no `-shm` it cannot open the file at all, which
// reads as null. A database without OpenCode 2's tables (OpenCode 1 keeps its messages in `message`) reads as null
// too: its cost is unknown, never nothing.

var opencodeMessages = map[string]bool{"user": true, "assistant": true, "synthetic": true, "idle": true}

func opencodePath(home string) string {
	return filepath.Join(home, ".local", "share", "opencode", "opencode.db")
}

// openReadOnly opens the database file read-only; extra is more URI query (`immutable=1`).
func openReadOnly(path, extra string) (*sql.DB, error) {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // a Windows drive: file:///C:/...
	}
	uri := (&url.URL{Scheme: "file", Path: p}).String() + "?mode=ro" + extra + "&_pragma=busy_timeout(2000)"
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func jsonObject(v any) map[string]any {
	var text []byte
	switch t := v.(type) {
	case string:
		text = []byte(t)
	case []byte:
		text = t
	default:
		return nil
	}
	var value any
	if json.Unmarshal(text, &value) != nil {
		return nil
	}
	return asMap(value)
}

func opencodeStatus(home string) (*reading, error) {
	path := opencodePath(home)
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return nil, nil
	}
	latest, err := mtime(path)
	if err != nil {
		return nil, err
	}
	read := &reading{mtime: latest}
	db, err := openReadOnly(path, "")
	if err == nil {
		defer db.Close()
		if current, err := opencodeCurrent(db); err == nil {
			current.mtime = latest
			return current, nil
		}
	}
	read.readable = opencodeUnused(path)
	read.usages = []prices.Message{}
	return read, nil
}

// opencodeUnused is true when no OpenCode session has used the database: the set-up (`opencode models --standalone`)
// and the login pushes make one with no `-shm`, which a read-only open cannot read. With no write-ahead log the main
// file is the whole database, so an immutable open is exact; a log with content, or any row of messages, is not
// provable and stays unknown.
func opencodeUnused(path string) bool {
	if info, err := os.Stat(path + "-wal"); err == nil && info.Size() > 0 {
		return false
	}
	db, err := openReadOnly(path, "&immutable=1")
	if err != nil {
		return false
	}
	defer db.Close()
	var rows int
	return db.QueryRow("select count(*) from session_message").Scan(&rows) == nil && rows == 0
}

func opencodeUsage(data map[string]any, created any) (prices.Message, error) {
	tokens := asMap(data["tokens"])
	cache := asMap(tokens["cache"])
	m := prices.Message{Recorded: recordedCost(data["cost"]), At: atSeconds(created), Model: asString(asMap(data["model"])["id"])}
	var err error
	if m.Tokens[prices.KindInput], err = count(tokens["input"]); err != nil {
		return m, err
	}
	output, err := number(tokens["output"])
	if err != nil {
		return m, err
	}
	reasoning, err := number(tokens["reasoning"])
	if err != nil {
		return m, err
	}
	m.Tokens[prices.KindOutput] = int64(output + reasoning)
	if m.Tokens[prices.KindCacheRead], err = count(cache["read"]); err != nil {
		return m, err
	}
	m.Tokens[prices.KindCacheWrite5m], err = count(cache["write"])
	return m, err
}

// opencodeCurrent reads `session_message` rows: a turn ends with an `idle` message, also after a refused permission
// or a failed model call; a question is a `question` tool part not yet completed. A row that is not a JSON object
// leaves the cost unknown, a newest message of another type the turn.
func opencodeCurrent(db *sql.DB) (*reading, error) {
	rows, err := db.Query("select data, time_created from session_message where type='assistant'")
	if err != nil {
		return nil, err
	}
	read := &reading{readable: true}
	usages := []prices.Message{}
	for rows.Next() {
		var text, created any
		if err := rows.Scan(&text, &created); err != nil {
			rows.Close()
			return nil, err
		}
		data := jsonObject(text)
		if data == nil {
			rows.Close()
			return &reading{}, nil // a row that cannot be read: the cost and the turn are unknown
		}
		m, err := opencodeUsage(data, created)
		if err != nil {
			rows.Close()
			return &reading{}, nil
		}
		if m.Model != "" {
			usages = append(usages, m)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	read.usages = usages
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

// opencodeSessions reads OpenCode 2's `session_v2` rows (`directory`, `parent_id`): a child session's messages belong
// to its top-level ancestor. A session is changed by the update time of its own row, messages or parts (never the
// database file's time); the database unreadable gives one entry with null costs.
func opencodeSessions(home string, since float64) ([]sessionRead, []string, error) {
	path := opencodePath(home)
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return []sessionRead{}, []string{}, nil
	}
	reads, present, err := readOpencodeSessions(path, since)
	if err != nil {
		return []sessionRead{{harness: "opencode"}}, nil, nil
	}
	return reads, present, nil
}

type opencodeRow struct {
	parent, directory *string
	created, updated  float64
}

func nullString(v any) *string {
	if s, ok := v.(string); ok {
		return &s
	}
	return nil
}

func millis(v any) float64 {
	n, _ := number(v)
	return n
}

func readOpencodeSessions(path string, since float64) ([]sessionRead, []string, error) {
	db, err := openReadOnly(path, "")
	if err != nil {
		return nil, nil, err
	}
	defer db.Close()
	rows := map[string]opencodeRow{}
	var order []string
	result, err := db.Query("select id, parent_id, directory, time_created, time_updated from session_v2")
	if err != nil {
		return nil, nil, err
	}
	for result.Next() {
		var id, parent, directory, created, updated any
		if err := result.Scan(&id, &parent, &directory, &created, &updated); err != nil {
			result.Close()
			return nil, nil, err
		}
		key := asString(id)
		if _, seen := rows[key]; !seen {
			order = append(order, key)
		}
		rows[key] = opencodeRow{nullString(parent), nullString(directory), millis(created), millis(updated)}
	}
	result.Close()
	if err := result.Err(); err != nil {
		return nil, nil, err
	}
	touched, spans := map[string]float64{}, map[string][2]any{}
	for _, query := range []string{"select session_id, max(time_updated) from session_message group by session_id", "select session_id, max(time_updated) from session_part group by session_id"} {
		result, err := db.Query(query)
		if err != nil {
			return nil, nil, err
		}
		for result.Next() {
			var id, updated any
			if err := result.Scan(&id, &updated); err != nil {
				result.Close()
				return nil, nil, err
			}
			touched[asString(id)] = max(touched[asString(id)], millis(updated))
		}
		result.Close()
		if err := result.Err(); err != nil {
			return nil, nil, err
		}
	}
	result, err = db.Query("select session_id, min(time_created), max(time_created) from session_message group by session_id")
	if err != nil {
		return nil, nil, err
	}
	for result.Next() {
		var id, low, high any
		if err := result.Scan(&id, &low, &high); err != nil {
			result.Close()
			return nil, nil, err
		}
		spans[asString(id)] = [2]any{low, high}
	}
	result.Close()
	if err := result.Err(); err != nil {
		return nil, nil, err
	}
	groups, owners := map[string][]string{}, []string{}
	for _, key := range order {
		owner := opencodeTop(rows, key)
		if _, seen := groups[owner]; !seen {
			owners = append(owners, owner)
		}
		groups[owner] = append(groups[owner], key)
	}
	reads := []sessionRead{}
	for _, owner := range owners {
		members := groups[owner]
		changed := false
		for _, key := range members {
			changed = changed || max(rows[key].updated, touched[key]) > since*1000
		}
		if !changed {
			continue // no message of an unchanged session is loaded
		}
		usages, readable, err := opencodeUsages(db, members)
		if err != nil {
			return nil, nil, err
		}
		var times []*float64
		for _, key := range members {
			if both, ok := spans[key]; ok && both[0] != nil {
				times = append(times, atSeconds(both[0]), atSeconds(both[1]))
			} else {
				created := rows[key].created
				times = append(times, atSeconds(created))
			}
		}
		first, last := span(times)
		id := owner
		read := sessionRead{harness: "opencode", id: &id, folder: rows[owner].directory, first: first, last: last, usages: usages, readable: readable}
		reads = append(reads, read)
	}
	sort.Strings(owners)
	return reads, owners, nil
}

// opencodeTop is the session's top-level ancestor, by `parent_id` (a cycle stops after 100 hops).
func opencodeTop(rows map[string]opencodeRow, key string) string {
	current := key
	for hops := 0; hops < 100; hops++ {
		parent := rows[current].parent
		if parent == nil {
			break
		}
		if _, ok := rows[*parent]; !ok {
			break
		}
		current = *parent
	}
	return current
}

// opencodeUsages are the usages of the assistant messages of the sessions; readable is false when a message cannot be read.
func opencodeUsages(db *sql.DB, members []string) (usages []prices.Message, readable bool, err error) {
	usages = []prices.Message{}
	for _, key := range members {
		rows, err := db.Query("select data, time_created from session_message where type='assistant' and session_id=?", key)
		if err != nil {
			return nil, false, err
		}
		for rows.Next() {
			var text, created any
			if err := rows.Scan(&text, &created); err != nil {
				rows.Close()
				return nil, false, err
			}
			data := jsonObject(text)
			if data == nil {
				rows.Close()
				return nil, false, nil
			}
			m, err := opencodeUsage(data, created)
			if err != nil {
				rows.Close()
				return nil, false, nil
			}
			if m.Model != "" {
				usages = append(usages, m)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, false, err
		}
	}
	return usages, true, nil
}
