package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
)

// A host with a job's token and no bucket key (a product box) writes, lists and reads that job's own folder through
// serve's signed links and nothing outside it, and its wait ends with an event serve relayed, never with what the bucket
// says of itself.
func TestAJobsTokenReadsAndWritesOnlyItsOwnFolderWithNoBucketKey(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	granted := e.token("runs", "j1", 0)
	if !granted.OK {
		t.Fatal(granted.Error)
	}
	tokenFile := filepath.Join(dir, "token.json")
	data, _ := json.Marshal(jobFile{Token: granted.Token, TSAuthKey: granted.TSAuthKey, Broker: e.srv.ClientURL()})
	write(t, tokenFile, string(data))
	other := "another job's"
	e.s3.seed("ci-logs/runs/j2/result.json", other)
	folder := filepath.Join(dir, "results")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(folder, "result.json"), `{"outcome":"tested"}`)
	call := func(args ...string) (int, string, string) { return run(t, nil, args...) }

	if code, out, errs := call("put-dir", "ci-logs/runs/j1", folder, "--token-file", tokenFile); code != 0 || !strings.Contains(out, "put ci-logs/runs/j1/result.json") {
		t.Fatalf("put-dir: %d %q %q", code, out, errs)
	}
	if code, out, errs := call("list", "ci-logs/runs/j1/", "--token-file", tokenFile); code != 0 || out != "ci-logs/runs/j1/result.json\t20\n" {
		t.Errorf("list: %d %q %q", code, out, errs)
	}
	if code, out, errs := call("get", "ci-logs/runs/j1/result.json", "--sha256", sum(`{"outcome":"tested"}`), "--token-file", tokenFile); code != 0 || out != `{"outcome":"tested"}` {
		t.Errorf("get: %d %q %q", code, out, errs)
	}
	if code, out, errs := call("get", "ci-logs/runs/j1/result.json", "--sha256", sum("other"), "--token-file", tokenFile); code != 1 || out != "" || !strings.Contains(errs, "nothing written") {
		t.Errorf("get with another hash: %d %q %q", code, out, errs)
	}
	if code, _, errs := call("get", "ci-logs/runs/j1/none.json", "--token-file", tokenFile); code != 1 || !strings.Contains(errs, "not found") {
		t.Errorf("get of nothing: %d %q", code, errs)
	}
	for _, args := range [][]string{{"get", "ci-logs/runs/j2/result.json"}, {"get", "ci-logs/runs/j1/../j2/result.json"}, {"list", "ci-logs/runs/j2/"},
		{"list", "ci-logs/runs/"}, {"list", "ci-logs/runs/j1/../j2"}, {"put-dir", "ci-logs/runs/j2", folder}} {
		code, out, errs := call(append(args, "--token-file", tokenFile)...)
		if code == 0 || strings.Contains(out, other) || !strings.Contains(errs, "refused") {
			t.Errorf("%v: %d %q %q", args, code, out, errs)
		}
	}

	keyless := filepath.Join(dir, "cistore.toml")
	write(t, keyless, "[broker]\nurl = \""+e.srv.ClientURL()+"\"\ndriver_credentials = \""+filepath.ToSlash(filepath.Join(e.broker, brokerconf.DriverCred))+"\"\n")
	if code, out, errs := call("wait", "ci-logs/runs/j1/result.json", "--timeout", "5", "--config", keyless); code != 0 || out != "event "+sum(`{"outcome":"tested"}`)+"\n" {
		t.Errorf("wait: %d %q %q", code, out, errs)
	}
	if code, _, errs := call("wait", "ci-logs/runs/j2/result.json", "--timeout", "1", "--config", keyless); code != 1 || !strings.Contains(errs, "not there") {
		t.Errorf("wait for an object with no event: %d %q", code, errs)
	}
}
