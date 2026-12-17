package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const token = "swordfish-marker-not-a-real-login"

var fixedNow = time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

func newEnv(t *testing.T) env {
	t.Helper()
	return env{home: t.TempDir(), now: func() time.Time { return fixedNow }}
}

func payloadJSON(harness, access string) string {
	b, _ := json.Marshal(map[string]string{"harness": harness, "access": access})
	return string(b)
}

// push runs the receiver and fails the test if the token reached its output.
func push(t *testing.T, e env, input string) (int, string) {
	t.Helper()
	var out bytes.Buffer
	code := run(nil, strings.NewReader(input), &out, e)
	if strings.Contains(out.String(), token) {
		t.Fatalf("the token reached the output: %q", out.String())
	}
	return code, out.String()
}

// makeDB makes the database OpenCode would, with the credential table and some rows.
func makeDB(t *testing.T, e env, stmts ...string) *sql.DB {
	t.Helper()
	path := e.opencodeDB()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := openDB(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	all := append([]string{`CREATE TABLE credential (id TEXT PRIMARY KEY, integration_id TEXT NOT NULL, label TEXT, value TEXT NOT NULL,
		connector_id TEXT, method_id TEXT, active INTEGER NOT NULL DEFAULT 1, time_created INTEGER, time_updated INTEGER)`}, stmts...)
	for _, s := range all {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func readPI(t *testing.T, e env) map[string]map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(e.home, ".pi", "agent", "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	var entries map[string]map[string]any
	if err := json.Unmarshal(data, &entries); err != nil {
		t.Fatal(err)
	}
	return entries
}

func TestBothStoresFromEitherHarness(t *testing.T) {
	for name, tc := range map[string]struct {
		harness  string
		dataHome bool
	}{"pi harness, home folder": {"pi", false}, "opencode harness, XDG_DATA_HOME": {"opencode", true}} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			if tc.dataHome {
				e.dataHome = filepath.Join(t.TempDir(), "xdg")
			}
			db := makeDB(t, e,
				`INSERT INTO credential (id, integration_id, label, value, active) VALUES ('own-login', 'openai', 'made by OpenCode', '{}', 1)`,
				`INSERT INTO credential (id, integration_id, label, value, active) VALUES ('other-int', 'anthropic', 'x', '{}', 1)`)
			piPath := filepath.Join(e.home, ".pi", "agent", "auth.json")
			os.MkdirAll(filepath.Dir(piPath), 0o755)
			os.WriteFile(piPath, []byte(`{"anthropic":{"type":"api_key","key":"keep-me"},"openai":{"type":"oauth"}}`), 0o600)

			for round := 0; round < 2; round++ { // the second push updates the row; it is never added twice
				code, out := push(t, e, payloadJSON(tc.harness, token))
				want := "pi: written\nopencode: " + map[int]string{0: "created", 1: "updated"}[round] + "\n"
				if code != 0 || out != want {
					t.Fatalf("round %d: code %d, output %q, want %q", round, code, out, want)
				}
			}
			pi := readPI(t, e)
			if pi["anthropic"]["key"] != "keep-me" || pi["openai"]["type"] != "api_key" || pi["openai"]["key"] != token || len(pi["openai"]) != 2 {
				t.Fatalf("auth.json: %v", pi)
			}
			var n, active int
			db.QueryRow(`SELECT count(*) FROM credential WHERE integration_id='openai'`).Scan(&n)
			db.QueryRow(`SELECT active FROM credential WHERE id='own-login'`).Scan(&active)
			if n != 2 || active != 0 {
				t.Fatalf("openai rows %d, OpenCode's own row active %d; want 2 and 0", n, active)
			}
			db.QueryRow(`SELECT active FROM credential WHERE id='other-int'`).Scan(&active)
			if active != 1 {
				t.Fatal("another integration's row was changed")
			}
			var value string
			var rowActive int
			var updated int64
			db.QueryRow(`SELECT value, active, time_updated FROM credential WHERE id=?`, rowID).Scan(&value, &rowActive, &updated)
			var v struct {
				Type, MethodID, Refresh, Access string
				Expires                         int64
				Metadata                        struct {
					ClientID string
					Scopes   []string
				}
			}
			if err := json.Unmarshal([]byte(value), &v); err != nil {
				t.Fatal(err)
			}
			wantExpiry := fixedNow.UnixMilli() + 10*365*86400*1000
			if rowActive != 1 || updated != fixedNow.UnixMilli() || v.Type != "oauth" || v.MethodID != "chatgpt-token-sharing" || v.Access != token ||
				v.Refresh != placeholderRefresh || v.Expires != wantExpiry || v.Metadata.ClientID != placeholderClient || len(v.Metadata.Scopes) != 6 {
				t.Fatalf("row: active %d value %s", rowActive, value)
			}
		})
	}
}

func TestOnlyTheOwnStoreFailsTheRun(t *testing.T) {
	// No database: the OpenCode payload fails, the PI one carries the other store's failure as a line.
	e := newEnv(t)
	code, out := push(t, e, payloadJSON("opencode", token))
	if code != 1 || out != "pi: written\nopencode: no database yet\n" {
		t.Fatalf("opencode payload: code %d, output %q", code, out)
	}
	e = newEnv(t)
	code, out = push(t, e, payloadJSON("pi", token))
	if code != 0 || out != "pi: written\nopencode: no database yet\n" {
		t.Fatalf("pi payload: code %d, output %q", code, out)
	}
	// A PI file that is not JSON is left as it is: a failure for a pi payload, a line for an opencode one.
	for harness, wantCode := range map[string]int{"pi": 1, "opencode": 0} {
		e = newEnv(t)
		makeDB(t, e)
		piPath := filepath.Join(e.home, ".pi", "agent", "auth.json")
		os.MkdirAll(filepath.Dir(piPath), 0o755)
		os.WriteFile(piPath, []byte("not json"), 0o600)
		code, out = push(t, e, payloadJSON(harness, token))
		after, _ := os.ReadFile(piPath)
		if code != wantCode || !strings.HasPrefix(out, "pi: auth.json is not JSON; left as it is\nopencode: created") || string(after) != "not json" {
			t.Fatalf("%s payload: code %d, output %q, file %q", harness, code, out, after)
		}
	}
	// A credential table of another shape is not touched, and its refusal does not name a value.
	e = newEnv(t)
	db := makeDB(t, e)
	db.Exec(`DROP TABLE credential`)
	db.Exec(`CREATE TABLE credential (id TEXT, value TEXT)`)
	code, out = push(t, e, payloadJSON("opencode", token))
	if code != 1 || !strings.Contains(out, "opencode: the credential table is not the one this was written for") {
		t.Fatalf("code %d, output %q", code, out)
	}
}

func TestRefusedInputWritesNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		input string
		code  int
	}{
		"no token":         {`{"harness":"pi"}`, 1},
		"empty token":      {payloadJSON("pi", ""), 1},
		"token not text":   {`{"harness":"pi","access":5}`, 1},
		"unknown harness":  {payloadJSON("codex", token), 1},
		"no harness":       {`{"access":"` + token + `"}`, 1},
		"not an object":    {`["pi"]`, 2},
		"not JSON":         {"pi " + token, 2},
		"empty":            {"", 2},
		"two objects":      {payloadJSON("pi", token) + payloadJSON("pi", token), 2},
		"null":             {"null", 2},
		"object then text": {payloadJSON("pi", token) + " junk", 2},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			makeDB(t, e)
			code, out := push(t, e, tc.input)
			if code != tc.code || out == "" {
				t.Fatalf("code %d, output %q", code, out)
			}
			if _, err := os.Stat(filepath.Join(e.home, ".pi")); err == nil {
				t.Fatal("PI's folder was made")
			}
			var n int
			db, _ := openDB(e.opencodeDB())
			defer db.Close()
			db.QueryRow(`SELECT count(*) FROM credential`).Scan(&n)
			if n != 0 {
				t.Fatal("a row was written")
			}
		})
	}
}

func TestPrepareOpenCodeThenPushFillsTheRow(t *testing.T) {
	e := newEnv(t)
	var args []string
	e.run = func(ctx context.Context, name string, a ...string) error {
		args = append([]string{name}, a...)
		makeDB(t, e) // what OpenCode does at its first start
		return nil
	}
	var out bytes.Buffer
	if code := run([]string{"prepare-opencode"}, nil, &out, e); code != 0 || out.String() != "opencode: database ready\n" {
		t.Fatalf("code %d, output %q", code, out.String())
	}
	if strings.Join(args, " ") != "opencode models --standalone" {
		t.Fatalf("ran %v", args)
	}
	if code, out := push(t, e, payloadJSON("pi", token)); code != 0 || out != "pi: written\nopencode: created\n" {
		t.Fatalf("code %d, output %q", code, out)
	}
	// An OpenCode that fails or leaves no database is one failed line.
	e = newEnv(t)
	e.run = func(context.Context, string, ...string) error { return context.DeadlineExceeded }
	out.Reset()
	if code := run([]string{"prepare-opencode"}, nil, &out, e); code != 1 || !strings.Contains(out.String(), "could not be made (timed out)") {
		t.Fatalf("code %d, output %q", code, out.String())
	}
	e.run = func(context.Context, string, ...string) error { return nil }
	out.Reset()
	if code := run([]string{"prepare-opencode"}, nil, &out, e); code != 1 || !strings.Contains(out.String(), "left no database") {
		t.Fatalf("code %d, output %q", code, out.String())
	}
}

func TestVersionLine(t *testing.T) {
	var out bytes.Buffer
	if code := run([]string{"--version"}, nil, &out, env{}); code != 0 || !strings.HasPrefix(out.String(), "pod-login v"+Version+" (efiongs-fomo ") || !strings.HasSuffix(out.String(), ")\n") {
		t.Fatalf("code %d, output %q", code, out.String())
	}
}
