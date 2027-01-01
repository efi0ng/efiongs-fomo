package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure Go, no cgo: the tool builds for Windows, Mac and Linux alike

	"github.com/efi0ng/efiongs-fomo/command"
)

// The Factory's own row: a login the target's OpenCode made itself is never overwritten, only made inactive.
const rowID = "cred_pushedlogin"

// The target holds an access token and no way to renew it: the row carries placeholder refresh and client values and an
// expiry ten years off, so OpenCode never tries a refresh of its own that could only fail. The Monitor sends the next
// token before this one lapses.
const (
	placeholderRefresh = "placeholder-not-a-refresh-token-pushed-by-a-monitor"
	placeholderClient  = "placeholder-not-a-client-id"
	expiryDays         = 10 * 365
	busyWait           = 15 * time.Second
	// OpenCode sometimes hangs at its start and works a moment later: each try has its own limit. All of them fit in the
	// three minutes dev-pod gives the command.
	prepareTimeout = 30 * time.Second
	prepareTries   = 3
)

var scopes = []string{"chatgpt.tokens.use.direct", "email", "offline_access", "openid", "profile", "resource.invoke"}

// credentialColumns is the shape of OpenCode 2.x's credential table this was written for; any other is left alone.
var credentialColumns = []string{"active", "connector_id", "id", "integration_id", "label", "method_id", "time_created", "time_updated", "value"}

// env is what a run reads from the machine, so a test can stand in for it.
type env struct {
	home     string
	dataHome string // XDG_DATA_HOME, or ""
	now      func() time.Time
	run      func(ctx context.Context, name string, args ...string) error // runs OpenCode in prepare-opencode
}

func (e env) opencodeDB() string {
	data := e.dataHome
	if data == "" {
		data = filepath.Join(e.home, ".local", "share")
	}
	return filepath.Join(data, "opencode", "opencode.db")
}

func openDB(path string) (*sql.DB, error) {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // a Windows drive: file:///C:/...
	}
	uri := (&url.URL{Scheme: "file", Path: p}).String() + "?_pragma=busy_timeout(" + fmt.Sprint(busyWait.Milliseconds()) + ")"
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// writeOpenCode sets OpenCode's credential row for "openai": the JSON value, active 1 on this row and 0 on the
// integration's others. The database and its tables are OpenCode's to make (`prepare-opencode`): a missing file or a table
// of another shape is refused, never created or changed. A running OpenCode reads the row again at each request.
func writeOpenCode(e env, access string) (string, error) {
	path := e.opencodeDB()
	if info, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) || (err == nil && info.IsDir()) {
		return "", errNoDatabase
	} else if err != nil {
		return "", err
	}
	now := e.now().UnixMilli()
	expires := now + expiryDays*86400*1000
	value, err := json.Marshal(map[string]any{
		"type": "oauth", "methodID": "chatgpt-token-sharing", "refresh": placeholderRefresh, "access": access, "expires": expires,
		"metadata": map[string]any{"clientID": placeholderClient, "scopes": scopes},
	})
	if err != nil {
		return "", err
	}
	failed := refusal("opencode: database error; nothing changed")
	db, err := openDB(path)
	if err != nil {
		return "", failed
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), busyWait+5*time.Second)
	defer cancel()
	conn, err := db.Conn(ctx)
	if err != nil {
		return "", failed
	}
	defer conn.Close()
	columns, err := tableColumns(ctx, conn)
	if err != nil {
		return "", failed
	}
	if !slices.Equal(columns, credentialColumns) {
		return "", refusal("opencode: the credential table is not the one this was written for; nothing changed")
	}
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return "", failed
	}
	existed, err := writeRow(ctx, conn, string(value), now)
	if err != nil {
		conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK")
		return "", failed
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK")
		return "", failed
	}
	if existed {
		return "opencode: updated", nil
	}
	return "opencode: created", nil
}

func tableColumns(ctx context.Context, conn *sql.Conn) ([]string, error) {
	rows, err := conn.QueryContext(ctx, "SELECT name FROM pragma_table_info('credential')")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names, rows.Err()
}

func writeRow(ctx context.Context, conn *sql.Conn, value string, now int64) (existed bool, err error) {
	var one int
	switch err := conn.QueryRowContext(ctx, "SELECT 1 FROM credential WHERE id = ?", rowID).Scan(&one); {
	case err == nil:
		existed = true
	case !errors.Is(err, sql.ErrNoRows):
		return false, err
	}
	if _, err := conn.ExecContext(ctx, "UPDATE credential SET active = 0 WHERE integration_id = 'openai' AND id != ?", rowID); err != nil {
		return false, err
	}
	if existed {
		_, err = conn.ExecContext(ctx, "UPDATE credential SET value = ?, active = 1, time_updated = ? WHERE id = ?", value, now, rowID)
	} else {
		_, err = conn.ExecContext(ctx, "INSERT INTO credential (id, integration_id, label, value, active, time_created, time_updated) VALUES (?, 'openai', ?, ?, 1, ?, ?)",
			rowID, "pushed by a monitor", value, now, now)
	}
	return existed, err
}

// prepareOpenCode starts OpenCode once so it makes its database, and again when a start hangs; `--standalone` leaves no
// background service behind.
func prepareOpenCode(e env) error {
	var err error
	for range prepareTries {
		if err = startOpenCode(e); !errors.Is(err, context.DeadlineExceeded) {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("OpenCode's database could not be made (%w)", exitReason(err))
	}
	if _, err := os.Stat(e.opencodeDB()); err != nil {
		return errors.New("OpenCode's database could not be made (it ran and left no database)")
	}
	return nil
}

// startOpenCode is one start, stopped at prepareTimeout: one that was is context.DeadlineExceeded, whatever the stopped
// process says of itself.
func startOpenCode(e env) error {
	ctx, cancel := context.WithTimeout(context.Background(), prepareTimeout)
	defer cancel()
	err := e.run(ctx, "opencode", "models", "--standalone")
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// exitReason is the process's exit status or the start error, never its output.
func exitReason(err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return fmt.Errorf("exit %d", exit.ExitCode())
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("timed out")
	}
	return errors.New("not started")
}

func runOpenCode(ctx context.Context, name string, args ...string) error {
	cmd := command.Context(ctx, name, args...)
	return cmd.Run() // output discarded
}
