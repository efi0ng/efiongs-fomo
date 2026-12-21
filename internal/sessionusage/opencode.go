package sessionusage

import (
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/jsonread"
	"github.com/efi0ng/efiongs-fomo/internal/prices"

	_ "modernc.org/sqlite" // pure Go, no cgo: the tool builds for Windows, Mac and Linux alike
)

// OpenCode 2: its SQLite database. Opened read-only through a URI; on a live WAL database SQLite reads the `-wal` and
// may update the `-shm` index (never the data), and where there is no `-shm` it cannot open the file at all, which
// reads as null. A database without OpenCode 2's tables (OpenCode 1 keeps its messages in `message`) reads as null
// too: its cost is unknown, never nothing.

// OpenCodeDataDir is OpenCode's data folder under a home folder.
func OpenCodeDataDir(home string) string { return filepath.Join(home, ".local", "share", "opencode") }

// OpenCodeDB is the database file in an OpenCode data folder.
func OpenCodeDB(dataDir string) string { return filepath.Join(dataDir, "opencode.db") }

// OpenCode is OpenCode's database, open read-only.
type OpenCode struct{ db *sql.DB }

// OpenOpenCode opens the database in an OpenCode data folder.
func OpenOpenCode(dataDir string) (*OpenCode, error) {
	db, err := openReadOnly(OpenCodeDB(dataDir), "")
	if err != nil {
		return nil, err
	}
	return &OpenCode{db}, nil
}

func (o *OpenCode) Close() error { return o.db.Close() }

// DB is the open database, for a reader of what a session is doing, which is not read here.
func (o *OpenCode) DB() *sql.DB { return o.db }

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

// OpenCodeUnused is true when no OpenCode session has used the database: the set-up (`opencode models --standalone`)
// and the login pushes make one with no `-shm`, which a read-only open cannot read. With no write-ahead log the main
// file is the whole database, so an immutable open is exact; a log with content, or any row of messages, is not
// provable and stays unknown.
func OpenCodeUnused(dataDir string) bool {
	path := OpenCodeDB(dataDir)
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
	tokens := jsonread.AsMap(data["tokens"])
	cache := jsonread.AsMap(tokens["cache"])
	m := prices.Message{Recorded: jsonread.RecordedCost(data["cost"]), At: jsonread.AtSeconds(created), Model: jsonread.AsString(jsonread.AsMap(data["model"])["id"])}
	var err error
	if m.Tokens[prices.KindInput], err = jsonread.Count(tokens["input"]); err != nil {
		return m, err
	}
	output, err := jsonread.Number(tokens["output"])
	if err != nil {
		return m, err
	}
	reasoning, err := jsonread.Number(tokens["reasoning"])
	if err != nil {
		return m, err
	}
	m.Tokens[prices.KindOutput] = int64(output + reasoning)
	if m.Tokens[prices.KindCacheRead], err = jsonread.Count(cache["read"]); err != nil {
		return m, err
	}
	m.Tokens[prices.KindCacheWrite5m], err = jsonread.Count(cache["write"])
	return m, err
}

// Usages are the priced assistant messages of every session in the database; readable is false when a message cannot
// be read (the cost is then unknown).
func (o *OpenCode) Usages() (usages []prices.Message, readable bool, err error) {
	return opencodeUsages(o.db, "select data, time_created from session_message where type='assistant'")
}

// opencodeUsages are the usages of the assistant messages a query gives (`data`, `time_created`); readable is false
// when a message cannot be read.
func opencodeUsages(db *sql.DB, query string, args ...any) (usages []prices.Message, readable bool, err error) {
	usages = []prices.Message{}
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var text, created any
		if err := rows.Scan(&text, &created); err != nil {
			return nil, false, err
		}
		data := jsonread.Object(text)
		if data == nil {
			return nil, false, nil
		}
		m, err := opencodeUsage(data, created)
		if err != nil {
			return nil, false, nil
		}
		if m.Model != "" {
			usages = append(usages, m)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	return usages, true, nil
}

// OpenCodeSessions reads OpenCode 2's `session_v2` rows (`directory`, `parent_id`): a child session's messages belong
// to its top-level ancestor, so each session given is a top-level one. A session is changed by the update time of its
// own row, messages or parts (never the database file's time); no message of an unchanged session is loaded. A data
// folder with no database gives none; a database that cannot be read, an error.
func OpenCodeSessions(dataDir string, since float64) ([]Session, []string, error) {
	if info, err := os.Stat(OpenCodeDB(dataDir)); err != nil || info.IsDir() {
		return []Session{}, []string{}, nil
	}
	o, err := OpenOpenCode(dataDir)
	if err != nil {
		return nil, nil, err
	}
	defer o.Close()
	return o.sessions(since)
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
	n, _ := jsonread.Number(v)
	return n
}

func (o *OpenCode) sessions(since float64) ([]Session, []string, error) {
	db := o.db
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
		key := jsonread.AsString(id)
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
			touched[jsonread.AsString(id)] = max(touched[jsonread.AsString(id)], millis(updated))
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
		spans[jsonread.AsString(id)] = [2]any{low, high}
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
	reads := []Session{}
	for _, owner := range owners {
		members := groups[owner]
		changed := false
		for _, key := range members {
			changed = changed || max(rows[key].updated, touched[key]) > since*1000
		}
		if !changed {
			continue // no message of an unchanged session is loaded
		}
		usages, readable, err := o.memberUsages(members)
		if err != nil {
			return nil, nil, err
		}
		var times []*float64
		for _, key := range members {
			if both, ok := spans[key]; ok && both[0] != nil {
				times = append(times, jsonread.AtSeconds(both[0]), jsonread.AtSeconds(both[1]))
			} else {
				times = append(times, jsonread.AtSeconds(rows[key].created))
			}
		}
		first, last := jsonread.Span(times)
		reads = append(reads, Session{ID: owner, Folder: rows[owner].directory, First: first, Last: last, Usages: usages, Readable: readable})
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

// memberUsages are the usages of the assistant messages of the sessions; readable is false when a message cannot be read.
func (o *OpenCode) memberUsages(members []string) (usages []prices.Message, readable bool, err error) {
	usages = []prices.Message{}
	for _, key := range members {
		more, ok, err := opencodeUsages(o.db, "select data, time_created from session_message where type='assistant' and session_id=?", key)
		if err != nil || !ok {
			return nil, false, err
		}
		usages = append(usages, more...)
	}
	return usages, true, nil
}
