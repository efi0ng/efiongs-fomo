package landing

import (
	"context"
	"os"
	"reflect"
	"slices"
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

func TestCistorePutIfAbsentSaysWhetherItWroteAndSyncTakesAPrefixAndGlobs(t *testing.T) {
	var argv [][]string
	stdout := "put ci-logs/k\n"
	c := Cistore{Program: "cistore", Config: "c.toml", Run: func(_ context.Context, cmd Command) Result {
		argv = append(argv, cmd.Argv)
		return Result{Stdout: stdout}
	}}
	if made, err := c.PutIfAbsent(context.Background(), "k", "x"); err != nil || !made {
		t.Fatalf("made %v err %v", made, err)
	}
	stdout = "exists ci-logs/k\n"
	if made, err := c.PutIfAbsent(context.Background(), "k", "x"); err != nil || made {
		t.Fatalf("a key that is there: made %v err %v", made, err)
	}
	if !slices.Contains(argv[0], "--if-absent") {
		t.Errorf("argv %v", argv[0])
	}
	if err := c.Sync(context.Background(), "proj/sweeps/a/", "/cache/a", "*.json"); err != nil {
		t.Fatal(err)
	}
	want := []string{"cistore", "sync", "ci-logs/proj/sweeps/a", "/cache/a", "--only", "*.json", "--config", "c.toml"}
	if !reflect.DeepEqual(argv[2], want) {
		t.Errorf("argv %v, want %v", argv[2], want)
	}
}
