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
	abs, err := filepath.Abs(path) // a relative path would read as a wrong absolute one in the URI
	if err != nil {
		return nil, err
	}
	p := filepath.ToSlash(abs)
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
// file is the whole database, so an immutable open is exact; a log with content, or any row of messages or sessions, is not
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
	var rows int // a session row with no message is a session that spent: only a table with no row at all is unused
	return db.QueryRow("select (select count(*) from session_message) + (select count(*) from session_v2)").Scan(&rows) == nil && rows == 0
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

// queryer is a database or one of its transactions: a session's row and its messages are read in one transaction, so
// a write between them cannot split them.
type queryer interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

// read runs fn in one read transaction.
func (o *OpenCode) read(fn func(queryer) error) error {
	tx, err := o.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	return fn(tx)
}

// Usages are what every session in the database spent, each session by its own total (see sessionUsages); readable is
// false when a message cannot be read (the cost is then unknown). A database whose sessions have no token columns
// is an error: it reads as unknown, never as its messages alone.
func (o *OpenCode) Usages() (usages []prices.Message, readable bool, err error) {
	usages, readable = []prices.Message{}, true
	err = o.read(func(q queryer) error {
		rows, err := opencodeRows(q)
		if err != nil {
			return err
		}
		for _, row := range rows {
			more, ok, err := sessionUsages(q, row)
			if err != nil || !ok {
				readable = false
				return err
			}
			usages = append(usages, more...)
		}
		return nil
	})
	if err != nil || !readable {
		return nil, false, err
	}
	return usages, true, nil
}

// opencodeUsages are the usages of the assistant messages a query gives (`data`, `time_created`); readable is false
// when a message cannot be read.
func opencodeUsages(db queryer, query string, args ...any) (usages []prices.Message, readable bool, err error) {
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

// opencodeRow is a `session_v2` row: what the session spent in total, and the model and day it counts at when its
// messages do not say.
type opencodeRow struct {
	id                string
	parent, directory *string
	fork, unreadable  bool           // unreadable: a total that is not a number
	total             prices.Message // the row's own total, at the session's model and the day it began; Summed
	created, updated  float64
}

const opencodeRowQuery = "select id, parent_id, fork_session_id, directory, model, cost, tokens_input, tokens_output, tokens_reasoning, tokens_cache_read, tokens_cache_write, time_created, time_updated from session_v2"

// opencodeRows are the rows of `session_v2`, in table order. A query that fails (a table without the token columns)
// is an error, which reads as unknown.
func opencodeRows(q queryer) (rows []opencodeRow, err error) {
	result, err := q.Query(opencodeRowQuery)
	if err != nil {
		return nil, err
	}
	defer result.Close()
	for result.Next() {
		var id, parent, fork, directory, model, cost, input, output, reasoning, read, write, created, updated any
		if err := result.Scan(&id, &parent, &fork, &directory, &model, &cost, &input, &output, &reasoning, &read, &write, &created, &updated); err != nil {
			return nil, err
		}
		forked := nullString(fork)
		row := opencodeRow{id: jsonread.AsString(id), parent: nullString(parent), directory: nullString(directory), fork: forked != nil && *forked != "", created: millis(created), updated: millis(updated)}
		row.total = prices.Message{Model: opencodeModel(model), Recorded: jsonread.RecordedCost(cost), At: jsonread.AtSeconds(created), Summed: true}
		counts := [prices.Kinds]any{prices.KindInput: input, prices.KindCacheRead: read, prices.KindCacheWrite5m: write}
		for kind, v := range counts {
			var err error
			if row.total.Tokens[kind], err = jsonread.Count(v); err != nil {
				row.unreadable = true
			}
		}
		out, errOut := jsonread.Number(output)
		think, errThink := jsonread.Number(reasoning)
		row.unreadable = row.unreadable || errOut != nil || errThink != nil
		row.total.Tokens[prices.KindOutput] = int64(out + think)
		rows = append(rows, row)
	}
	return rows, result.Err()
}

// opencodeModel is the id of a session's model: its column holds an object with the id, or the id itself.
func opencodeModel(v any) string {
	if object := jsonread.Object(v); object != nil {
		return jsonread.AsString(object["id"])
	}
	return jsonread.AsString(v)
}

// sessionUsages are what a session spent: its own total is the figure. Its assistant and compaction messages give the
// split by model and day; what the total holds beyond them (a naming call, which has no message) is one more usage, at
// the session's model and the day it began, with the cost OpenCode wrote for it or else priced (a session with no model keeps the cost written). A fork counts its own
// total alone: its messages are copies its original already counts. ok is false when a message cannot be read.
func sessionUsages(q queryer, row opencodeRow) (usages []prices.Message, ok bool, err error) {
	if row.unreadable {
		return nil, false, nil
	}
	usages = []prices.Message{}
	left := row.total
	if !row.fork {
		if usages, ok, err = opencodeUsages(q, "select data, time_created from session_message where type in ('assistant', 'compaction') and session_id=?", row.id); err != nil || !ok {
			return nil, false, err
		}
		for i := range usages { // the row is the figure: messages are its split and never add to it
			m := &usages[i]
			for kind, n := range m.Tokens {
				m.Tokens[kind] = min(n, left.Tokens[kind])
				left.Tokens[kind] -= m.Tokens[kind]
			}
			m.Recorded = min(m.Recorded, max(0, left.Recorded))
			left.Recorded -= m.Recorded
		}
		if left.Recorded < 1e-9 { // a rounding rest is no cost OpenCode wrote
			left.Recorded = 0
		}
	}
	if (left.Model != "" || left.Recorded > 0) && (left.Recorded > 0 || left.Tokens != [prices.Kinds]int64{}) {
		usages = append(usages, left)
	}
	return usages, true, nil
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

func (o *OpenCode) sessions(since float64) (reads []Session, owners []string, err error) {
	err = o.read(func(q queryer) error {
		reads, owners, err = sessionsIn(q, since)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return reads, owners, nil
}

func sessionsIn(db queryer, since float64) ([]Session, []string, error) {
	list, err := opencodeRows(db)
	if err != nil {
		return nil, nil, err
	}
	rows := map[string]opencodeRow{}
	var order []string
	for _, row := range list {
		if _, seen := rows[row.id]; !seen {
			order = append(order, row.id)
		}
		rows[row.id] = row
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
	result, err := db.Query("select session_id, min(time_created), max(time_created) from session_message group by session_id")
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
		usages, readable, err := memberUsages(db, members, rows)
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

// memberUsages are what the sessions spent (see sessionUsages); readable is false when a total or a message cannot be read.
func memberUsages(q queryer, members []string, rows map[string]opencodeRow) (usages []prices.Message, readable bool, err error) {
	usages = []prices.Message{}
	for _, key := range members {
		more, ok, err := sessionUsages(q, rows[key])
		if err != nil || !ok {
			return nil, false, err
		}
		usages = append(usages, more...)
	}
	return usages, true, nil
}
