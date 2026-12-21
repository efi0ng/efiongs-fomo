package sessionusage

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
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
