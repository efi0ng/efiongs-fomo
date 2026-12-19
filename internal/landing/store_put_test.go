package landing

import (
	"context"
	"os"
	"reflect"
	"testing"
)

func TestCistorePutSendsTheTextAsAFileUnderCiLogs(t *testing.T) {
	var argv []string
	var sent string
	c := Cistore{Program: "cistore", Config: "c.toml", Secrets: []string{"s.env"}, Run: func(_ context.Context, cmd Command) Result {
		argv = cmd.Argv
		data, _ := os.ReadFile(cmd.Argv[3])
		sent = string(data)
		return Result{}
	}}
	if err := c.Put(context.Background(), "proj/releases/x.json", `{"a":1}`); err != nil {
		t.Fatal(err)
	}
	want := []string{"cistore", "put", "ci-logs/proj/releases/x.json", argv[3], "--config", "c.toml", "--secrets-file", "s.env"}
	if !reflect.DeepEqual(argv, want) || sent != `{"a":1}` {
		t.Errorf("argv %v, sent %q", argv, sent)
	}
	if _, err := os.Stat(argv[3]); err == nil {
		t.Errorf("the temporary file is left")
	}
}
