package sessionusage

import (
	"database/sql"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/prices"
)

func TestOpenOpenCodeThroughARelativePath(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	writer, err := sql.Open("sqlite", OpenCodeDB(data))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Exec(`create table session_message (id text); insert into session_message values ('m1')`); err != nil {
		t.Fatal(err)
	}
	writer.Close()

	t.Chdir(root)
	o, err := OpenOpenCode("data")
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	var n int
	if err := o.DB().QueryRow("select count(*) from session_message").Scan(&n); err != nil || n != 1 {
		t.Fatalf("a relative data folder: %d rows, %v", n, err)
	}
}

// A fork's total and a session's rest add up several requests: with no cost recorded they have the short rates, however
// many prompt tokens they hold.
func TestASummedOpenCodeUsageHasTheShortRates(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "opencode.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	script := `create table session_message (id text, session_id text, type text, seq integer, time_created integer, time_updated integer, data text);
create table session_v2 (id text, project_id text, parent_id text, fork_session_id text, directory text, model text, cost real, tokens_input integer, tokens_output integer, tokens_reasoning integer, tokens_cache_read integer, tokens_cache_write integer, time_created integer, time_updated integer);
insert into session_v2 values ('fork', 'p', null, 'original', 'dir', '{"id":"gpt-6.2-sol"}', 0, 200000, 1000, 0, 50000, 30000, 1, 1);
insert into session_v2 values ('rest', 'p', null, null, 'dir', '{"id":"gpt-6.2-sol"}', 0, 300000, 0, 0, 0, 0, 1, 1);`
	if _, err := db.Exec(script); err != nil {
		t.Fatal(err)
	}
	rows, err := opencodeRows(db)
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows %v, %v", rows, err)
	}
	list, err := prices.Parse(prices.Builtin)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{
		"fork": (200000*2 + 1000*10 + 50000*0.1 + 30000*2.5) / 1e6, // 280,000 prompt tokens, at the short rates
		"rest": 300000 * 2 / 1e6,                                   // no message: the whole total is the rest
	}
	for _, row := range rows {
		usages, ok, err := sessionUsages(db, row)
		if err != nil || !ok || len(usages) != 1 {
			t.Fatalf("%s: %v, %v, %v", row.id, usages, ok, err)
		}
		if usd, priced := list.CostOf(usages[0]); !priced || math.Abs(usd-want[row.id]) > 1e-12 {
			t.Errorf("%s: %v, %v, want %v", row.id, usd, priced, want[row.id])
		}
	}
}
