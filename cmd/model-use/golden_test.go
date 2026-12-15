package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The goldens in testdata/golden are the output of the Python reader this tool replaces, run once on the same
// synthetic homes at the clock below with each file's time fixed (testdata/homes/<name>/mtimes.json): `days`, `now`
// and the changed-since test depend on both.

type goldenCase struct {
	Name     string              `json:"name"`
	Home     string              `json:"home"`
	Command  string              `json:"command"`
	Settings bool                `json:"settings"`
	Prices   string              `json:"prices"`
	Since    float64             `json:"since"`
	Known    map[string][]string `json:"known"`
	Held     map[string]float64  `json:"held"`
}

func loadCases(t *testing.T) ([]goldenCase, time.Time) {
	t.Helper()
	var file struct {
		Now   time.Time    `json:"now"`
		Cases []goldenCase `json:"cases"`
	}
	data, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	return file.Cases, file.Now
}

// buildHome makes a home in a temporary folder from a fixture: its files, its OpenCode database from `opencode.sql`
// and every file's time.
func buildHome(t *testing.T, name string) string {
	t.Helper()
	source := filepath.Join("testdata", "homes", name)
	home := t.TempDir()
	err := filepath.WalkDir(filepath.Join(source, "files"), func(path string, d fs.DirEntry, err error) error {
		if path == filepath.Join(source, "files") && errors.Is(err, fs.ErrNotExist) {
			return nil // git keeps no empty folder: a home with no files has none
		}
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(filepath.Join(source, "files"), path)
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		target := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	if script, err := os.ReadFile(filepath.Join(source, "opencode.sql")); err == nil {
		path := opencodePath(home)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		if _, err := db.Exec(string(script)); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	var times struct {
		Default float64            `json:"default"`
		Files   map[string]float64 `json:"files"`
	}
	data, err := os.ReadFile(filepath.Join(source, "mtimes.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &times); err != nil {
		t.Fatal(err)
	}
	err = filepath.WalkDir(home, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(home, path)
		at, ok := times.Files[filepath.ToSlash(rel)]
		if !ok {
			at = times.Default
		}
		moment := time.Unix(int64(at), 0)
		return os.Chtimes(path, moment, moment)
	})
	if err != nil {
		t.Fatal(err)
	}
	return home
}

// args is the command line of a case; the flags that name a project's files are given as a project would.
func (c goldenCase) args(t *testing.T, home string) []string {
	args := []string{c.Command, "--home", home}
	if c.Settings {
		args = append(args, "--paid-env-file", filepath.Join(home, "settings", "paid.env"), "--paid-key", "EXAMPLE_PAID_KEY")
		if c.Command == "status" {
			args = append(args, "--harness-file", filepath.Join(home, "settings", "harness"))
		}
	}
	if c.Prices != "" {
		args = append(args, "--prices", filepath.Join("testdata", c.Prices))
	}
	if c.Command == "sessions" {
		args = append(args, "--since", strconv.FormatFloat(c.Since, 'f', -1, 64))
		for flagName, value := range map[string]any{"--known": c.Known, "--held": c.Held} {
			if reflect.ValueOf(value).Len() == 0 {
				continue
			}
			data, _ := json.Marshal(value)
			path := filepath.Join(t.TempDir(), "state.json")
			if err := os.WriteFile(path, data, 0o644); err != nil {
				t.Fatal(err)
			}
			args = append(args, flagName, path)
		}
	}
	return args
}

func runCase(t *testing.T, args []string, now time.Time) (stdout, stderr string, code int) {
	t.Helper()
	var out, errs bytes.Buffer
	code = run(args, &out, &errs, func() time.Time { return now })
	return out.String(), errs.String(), code
}

func decode(t *testing.T, text string) any {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, text)
	}
	return value
}

func goldenOf(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "golden", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func runGolden(t *testing.T, command string) {
	cases, now := loadCases(t)
	for _, c := range cases {
		if c.Command != command {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			home := buildHome(t, c.Home)
			out, errs, code := runCase(t, c.args(t, home), now)
			if code != 0 || errs != "" {
				t.Fatalf("exit %d, stderr %q", code, errs)
			}
			want := goldenOf(t, c.Name)
			if !reflect.DeepEqual(decode(t, out), decode(t, want)) {
				t.Errorf("differs from the Python reader's output\n got: %s\nwant: %s", out, want)
			}
			if out != want {
				t.Logf("same values, other bytes\n got: %s\nwant: %s", out, want)
			}
		})
	}
}

// Field for field with the Python reader on each harness's synthetic files (claims 1, 2, 5, 6 among them).
func TestStatusMatchesTheReaderItPorts(t *testing.T) { runGolden(t, "status") }

func TestSessionsMatchTheReaderItPorts(t *testing.T) { runGolden(t, "sessions") }

func statusOf(t *testing.T, name string, flags ...string) (line string, parsed map[string]any) {
	t.Helper()
	_, now := loadCases(t)
	out, errs, code := runCase(t, append([]string{"status", "--home", buildHome(t, name)}, flags...), now)
	if code != 0 || errs != "" || strings.Count(out, "\n") != 1 {
		t.Fatalf("exit %d, stderr %q, stdout %q", code, errs, out)
	}
	return strings.TrimSuffix(out, "\n"), decode(t, out).(map[string]any)
}

// Claim 4: a line over 4000 bytes keeps an empty model; claim 2: a harness that ran and cannot be read gives null, never 0.
func TestStatusLineStaysShortAndAnUnreadableHarnessIsNullNeverZero(t *testing.T) {
	line, parsed := statusOf(t, "claude-many-models")
	model := parsed["model"].(map[string]any)
	if len(line) >= 4000 || model["usd"] != nil || len(model) != 2 || len(model["unpriced"].([]any)) != 0 {
		t.Errorf("want the empty model in under 4000 bytes, got %d bytes: %v", len(line), model)
	}
	for _, name := range []string{"claude-damaged", "opencode-badrow", "opencode-v1", "opencode-notdb"} {
		_, parsed := statusOf(t, name)
		if usd, present := parsed["model"].(map[string]any)["usd"]; !present || usd != nil {
			t.Errorf("%s: cost %v, want null", name, usd)
		}
	}
	if _, parsed := statusOf(t, "opencode-unused"); parsed["model"].(map[string]any)["usd"] != 0.0 {
		t.Errorf("an OpenCode database no session used costs nothing, got %v", parsed["model"])
	}
}

// Claim 5: a flag left out is "not known", as a file that is not there.
func TestAFlagLeftOutReadsAsNotKnown(t *testing.T) {
	home := buildHome(t, "mixed")
	_, now := loadCases(t)
	run := func(flags ...string) map[string]any {
		out, _, _ := runCase(t, append([]string{"status", "--home", home}, flags...), now)
		return decode(t, out).(map[string]any)
	}
	left := run()
	if left["plan"] != true || left["tests"] != false || left["model"].(map[string]any)["harness"] != "pi" {
		t.Errorf("no flags: want the newest harness (pi), plan route, no tests; got %v", left)
	}
	paid := run("--paid-env-file", filepath.Join(home, "settings", "paid.env"), "--paid-key", "EXAMPLE_PAID_KEY", "--harness-file", filepath.Join(home, "settings", "harness"))
	if paid["plan"] != false || paid["model"].(map[string]any)["harness"] != "opencode" {
		t.Errorf("flags given: want opencode on the paid route, got %v", paid)
	}
	if only := run("--paid-env-file", filepath.Join(home, "settings", "paid.env")); only["plan"] != true {
		t.Errorf("an env file with no key name names nothing: %v", only)
	}
	if missing := run("--paid-env-file", filepath.Join(home, "nothing"), "--paid-key", "EXAMPLE_PAID_KEY", "--process", "no-such-process-name"); missing["plan"] != true || missing["tests"] != false {
		t.Errorf("a missing file is not known: %v", missing)
	}
}

// Claim 6: `--prices FILE` replaces the built-in list; one that cannot be read leaves every model unpriced, never $0.
func TestPricesFlagReplacesTheBuiltInList(t *testing.T) {
	_, builtin := statusOf(t, "claude")
	_, custom := statusOf(t, "claude", "--prices", filepath.Join("testdata", "prices-custom.json"))
	if builtin["model"].(map[string]any)["usd"] == custom["model"].(map[string]any)["usd"] {
		t.Errorf("the replacement list priced nothing differently: %v", custom["model"])
	}
	home := buildHome(t, "claude")
	_, now := loadCases(t)
	out, errs, code := runCase(t, []string{"status", "--home", home, "--prices", filepath.Join(home, "no-such-list.json")}, now)
	model := decode(t, out).(map[string]any)["model"].(map[string]any)
	if code != 0 || !strings.Contains(errs, "unreadable") || model["usd"] != 0.0 || len(model["unpriced"].([]any)) == 0 {
		t.Errorf("an unreadable list: exit %d, stderr %q, model %v", code, errs, model)
	}
}

// Claim 1: each Claude message counts once across project folders and resumed transcripts, also against `known` owners.
func TestEachClaudeMessageCountsOnceAcrossFoldersAndOwners(t *testing.T) {
	_, now := loadCases(t)
	total := func(known map[string][]string) (sum float64, byID map[string]float64) {
		args := []string{"sessions", "--since", "0", "--home", buildHome(t, "resumed")}
		if known != nil {
			data, _ := json.Marshal(known)
			path := filepath.Join(t.TempDir(), "known.json")
			if err := os.WriteFile(path, data, 0o644); err != nil {
				t.Fatal(err)
			}
			args = append(args, "--known", path)
		}
		out, _, code := runCase(t, args, now)
		if code != 0 {
			t.Fatal(out)
		}
		byID = map[string]float64{}
		for _, s := range decode(t, out).(map[string]any)["sessions"].([]any) {
			entry := s.(map[string]any)
			sum += entry["usd"].(float64)
			byID[entry["id"].(string)] = entry["usd"].(float64)
		}
		return sum, byID
	}
	// a, b, c, o1, o2, f1 at $20 each (1M output), e at $10: each once, though a is in three transcripts and o1 in two (the tie goes to the earlier id)
	if sum, by := total(nil); sum != 130 || by["a-old"] != 40 || by["b-new"] != 20 || by["copy"] != 10 || by["fork"] != 40 || by["original"] != 20 {
		t.Errorf("sum %v, by session %v", sum, by)
	}
	if sum, by := total(map[string][]string{"b-new": {"a", "c"}}); sum != 130 || by["b-new"] != 40 || by["a-old"] != 20 {
		t.Errorf("known owner: sum %v, by session %v", sum, by)
	}
}

func snapshot(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	files := map[string][32]byte{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), "-shm") { // SQLite may update its index; never the data
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name()] = sha256.Sum256(data)
	}
	return files
}

// Claim 3: a read of a live OpenCode database with a write-ahead log changes none of its files.
func TestReadingALiveWALDatabaseChangesNoFile(t *testing.T) {
	home := t.TempDir()
	path := opencodePath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	writer, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	writer.SetMaxOpenConns(1) // the one connection stays open: the database is live
	script := `pragma journal_mode=wal; pragma wal_autocheckpoint=0;
create table session_message (id text, session_id text, type text, seq integer, time_created integer, time_updated integer, data text);
create table session_v2 (id text, project_id text, parent_id text, directory text, time_created integer, time_updated integer);
create table session_part (message_id text, session_id text, ordinal integer, type text, call_id text, time_created integer, time_updated integer, data text);
insert into session_message values ('m1', 's', 'assistant', 1, 1, 1, '{"model":{"id":"gpt-6.2-sol"},"cost":0.25}');
insert into session_v2 values ('s', 'p', null, 'dir', 1, 1);`
	if _, err := writer.Exec(script); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, filepath.Dir(path))
	if info, err := os.Stat(path + "-wal"); err != nil || info.Size() == 0 {
		t.Fatalf("the fixture has no write-ahead log with content: %v", err)
	}
	_, now := loadCases(t)
	for _, command := range [][]string{{"status", "--home", home}, {"sessions", "--since", "0", "--home", home}} {
		out, _, code := runCase(t, command, now)
		if code != 0 || !strings.Contains(out, "0.25") {
			t.Fatalf("%v: exit %d, %s", command, code, out)
		}
	}
	if after := snapshot(t, filepath.Dir(path)); !reflect.DeepEqual(before, after) {
		t.Errorf("a read changed the database's files:\nbefore %v\nafter  %v", before, after)
	}
}

func TestSessionsFilesAndFlags(t *testing.T) {
	_, now := loadCases(t)
	home := buildHome(t, "account")
	for name, args := range map[string][]string{
		"no --since":      {"sessions", "--home", home},
		"unknown command": {"nothing"},
		"no command":      nil,
	} {
		if _, errs, code := runCase(t, args, now); code != exitUsage || !strings.Contains(errs, "usage:") {
			t.Errorf("%s: exit %d, stderr %q", name, code, errs)
		}
	}
	damaged := filepath.Join(t.TempDir(), "known.json")
	if err := os.WriteFile(damaged, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, _, code := runCase(t, []string{"sessions", "--since", "0", "--home", home, "--known", damaged}, now); code != exitFailed || out != "" {
		t.Errorf("a damaged known file: exit %d, stdout %q", code, out)
	}
	missing := filepath.Join(t.TempDir(), "absent.json")
	if out, _, code := runCase(t, []string{"sessions", "--since", "0", "--home", home, "--known", missing, "--held", missing}, now); code != 0 || !strings.Contains(out, `"id":"c1"`) {
		t.Errorf("a file not made yet is empty: exit %d, stdout %q", code, out)
	}
}

func TestCostOf(t *testing.T) {
	prices, err := parsePrices(builtinPrices)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		message message
		usd     float64
		priced  bool
	}{
		{"recorded wins", message{Model: "claude-opus-5-5", Recorded: 0.5, Tokens: [kinds]int64{kindInput: 1e6}}, 0.5, true},
		{"no tokens", message{Model: "unknown"}, 0, true},
		{"unknown model", message{Model: "unknown", Tokens: [kinds]int64{kindInput: 1}}, 0, false},
		{"date suffix", message{Model: "claude-sonnet-5-5-20261201", Tokens: [kinds]int64{kindInput: 1e6}}, 2, true},
		{"context suffix", message{Model: "claude-sonnet-5-5[1m]", Tokens: [kinds]int64{kindInput: 1e6}}, 2, true},
		{"long prompt rates", message{Model: "claude-haiku-5-5", Tokens: [kinds]int64{kindInput: 100001}}, 100001 * 0.5 / 1e6, true},
		{"short prompt rates", message{Model: "claude-haiku-5-5", Tokens: [kinds]int64{kindInput: 100000}}, 100000 * 0.1 / 1e6, true},
		{"a kind with no price", message{Model: "gpt-6.2-sol", Tokens: [kinds]int64{kindCacheWrite5m: 1}}, 0, false},
	}
	for _, c := range cases {
		if usd, priced := prices.costOf(c.message); usd != c.usd || priced != c.priced {
			t.Errorf("%s: got %v, %v, want %v, %v", c.name, usd, priced, c.usd, c.priced)
		}
	}
}

func TestTimesAndOutputEncoding(t *testing.T) {
	at := func(v any) string {
		if s := atSeconds(v); s != nil {
			return strconv.FormatFloat(*s, 'f', -1, 64)
		}
		return "none"
	}
	for in, want := range map[any]string{
		"2026-12-11T09:00:00.000Z": "1796979600", "2026-12-11T09:00:00": "1796979600", "2026-12-11 11:00:00+02:00": "1796979600",
		float64(1796979600500): "1796979600.5", int64(1796979600000): "1796979600", "yesterday": "none", true: "none", nil: "none",
	} {
		if got := at(in); got != want {
			t.Errorf("atSeconds(%v) = %s, want %s", in, got, want)
		}
	}
	first := 1.5
	line, err := encodeLine(map[string]any{"usd": pyFloat(4), "at": floatPtr(&first), "name": "café \U0001F600 <&>", "none": floatPtr(nil)})
	want := `{"at":1.5,"name":"caf\u00e9 \ud83d\ude00 <&>","none":null,"usd":4.0}`
	if err != nil || line != want {
		t.Errorf("encodeLine = %s (%v), want %s", line, err, want)
	}
	keys := []string{"b", "a"}
	ordered := orderedMap[int]{}
	for i, key := range keys {
		ordered.set(key, i)
	}
	if text, _ := json.Marshal(ordered); string(text) != `{"b":0,"a":1}` {
		t.Errorf("an ordered map keeps the order its keys were set in: %s", text)
	}
}
