package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/progresslog"
	"github.com/efi0ng/efiongs-fomo/internal/progresslog/logtest"
)

// secretScanner redacts "SECRET" and counts it.
type secretScanner struct{}

func (secretScanner) Scan(_ context.Context, text string) (string, int, error) {
	return strings.ReplaceAll(text, "SECRET", progresslog.Redacted), strings.Count(text, "SECRET"), nil
}

// project is a checkout with a factory.toml whose [progress] table names a write and a read config and a dev-pod file.
func project(t *testing.T, table string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "factory.toml"), []byte(table), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

const tableText = "[progress]\nwrite = \"w.toml\"\nread = \"r.toml\"\ndev_pod = \"pod.toml\"\nfolder = \"records\"\ncistore = [\"" + "no-such-cistore" + "\"]\n"

type run struct {
	out, errs bytes.Buffer
	opened    []string
	bucket    *logtest.Bucket
}

func (r *run) app(stdin string, environ ...string) *app {
	return &app{out: &r.out, errs: &r.errs, stdin: strings.NewReader(stdin), environ: environ, scanner: secretScanner{}, pid: 1,
		nowMS: func() int64 { return 1797178599972 }, rand: func() string { return "67c523" },
		open: func(configFile string, _ []string) (progresslog.Bucket, error) {
			r.opened = append(r.opened, filepath.Base(configFile))
			return r.bucket, nil
		}}
}

// Claim 4 (the route is the spool folder where it exists, else the token, else the writing key; a pod with a token needs no
// bucket key) and claim 3 at the writer: the count is told, never the text.
func TestANoteGoesToTheSpoolElseTheTokensSpoolElseTheBucket(t *testing.T) {
	dir := project(t, tableText)
	t.Chdir(dir) // the settings are the working folder's project; --checkout gives the branch and head only
	spool := filepath.Join(t.TempDir(), "spool")
	os.WriteFile(filepath.Join(dir, "pod.toml"), []byte("[progress]\nspool = \""+filepath.ToSlash(spool)+"\"\n"), 0o600)
	args := []string{"append", "--step", "STEP-1", "--role", "executor", "--plan", "demo-1-sample", "--checkout", dir}
	key := "progress/demo-1-sample/entries/1797178599972-STEP-1-executor-67c523.md"

	// the pod's spool exists: a file there, no bucket
	os.MkdirAll(spool, 0o755)
	r := &run{bucket: logtest.New()}
	if code := r.app("a note with a SECRET\n", "FOMO_PROGRESS_TOKEN_FILE="+filepath.Join(t.TempDir(), "token")).run(args); code != 0 || r.out.String() != key+"\n" {
		t.Fatalf("spool: exit %d, out %q, err %q", code, r.out.String(), r.errs.String())
	}
	data, _ := os.ReadFile(filepath.Join(spool, "1797178599972-STEP-1-executor-67c523.json"))
	if !strings.Contains(string(data), "a note with a [REDACTED]") || strings.Contains(string(data), "SECRET") || len(r.opened) != 0 || r.errs.String() != "progress: redacted 1 possible secret(s) in the entry before writing it\n" {
		t.Errorf("spool file %s, opened %v, err %q", data, r.opened, r.errs.String())
	}

	// no spool folder, a token: the spool beside the token; cistore cannot run, so the note waits and says so
	os.RemoveAll(spool)
	tokenDir := t.TempDir()
	r = &run{bucket: logtest.New()}
	if code := r.app("note\n", "FOMO_PROGRESS_TOKEN_FILE="+filepath.Join(tokenDir, "token.json")).run(args); code != 0 {
		t.Fatalf("token: exit %d, err %q", code, r.errs.String())
	}
	if queued, _ := filepath.Glob(filepath.Join(tokenDir, "progress-spool", "*.json")); len(queued) != 1 || len(r.opened) != 0 || !strings.Contains(r.errs.String(), "1 entry(ies) wait in the spool") {
		t.Errorf("queued %v, opened %v, err %q", queued, r.opened, r.errs.String())
	}

	// neither: the writing key's bucket, under the project's folder
	r = &run{bucket: logtest.New()}
	if code := r.app("note\n").run(args); code != 0 || strings.Join(r.opened, " ") != "w.toml" || r.bucket.Objects["records/"+key] == "" {
		t.Errorf("bucket: exit %d, opened %v, objects %v", code, r.opened, r.bucket.Objects)
	}
}

// Exit codes: 0 done, 1 refused or not written, 2 a wrong command line or unusable settings; the link is the only secret-like
// thing on stdout, and not in any error; --version ends in the suite's version.
func TestExitCodesAndWhereTheLinkGoes(t *testing.T) {
	dir := project(t, tableText)
	t.Chdir(dir)
	good := []string{"--step", "STEP-1", "--role", "executor", "--plan", "demo-1-sample", "--checkout", dir}
	for name, c := range map[string]struct {
		args  []string
		stdin string
		want  int
	}{
		"no command":          {nil, "", 2},
		"an unknown command":  {[]string{"delete"}, "", 2},
		"an unknown flag":     {append([]string{"append", "--nope"}, good...), "x", 2},
		"no role":             {[]string{"append", "--step", "S", "--checkout", dir}, "x", 2},
		"a missing factory":   {[]string{"append", "--step", "S", "--role", "r", "--plan", "p", "--config", filepath.Join(dir, "none.toml")}, "x", 2},
		"show without a plan": {[]string{"show"}, "", 2},
		"a step with a space": {append([]string{"append"}, "--step", "A B", "--role", "r", "--plan", "p", "--checkout", dir), "x", 1},
		"an empty text":       {append([]string{"append"}, good...), "\n", 1},
		"a plan in capitals":  {[]string{"append", "--step", "S", "--role", "r", "--plan", "Demo", "--checkout", dir}, "x", 1},
		"show of a non-plan":  {[]string{"show", "Demo", "--config", filepath.Join(dir, "factory.toml")}, "", 1},
		"a good note":         {append([]string{"append"}, good...), "x", 0},
		"show with --session": {[]string{"show", "demo-1-sample", "--session", "s1", "--config", filepath.Join(dir, "factory.toml")}, "", 0},
	} {
		r := &run{bucket: logtest.New()}
		if code := r.app(c.stdin).run(c.args); code != c.want {
			t.Errorf("%s: exit %d, want %d (err %q)", name, code, c.want, r.errs.String())
		}
	}
	noTable := project(t, "[plan]\nbase = \"main\"\n")
	if r := (&run{bucket: logtest.New()}); r.app("x").run(append([]string{"append", "--config", filepath.Join(noTable, "factory.toml")}, good[:6]...)) != 2 {
		t.Errorf("a factory.toml with no [progress] table: %q", r.errs.String())
	}
	// a checkout whose own factory.toml has no [progress] table does not decide the settings
	if r := (&run{bucket: logtest.New()}); r.app("x").run(append([]string{"append", "--checkout", noTable}, good[:6]...)) != 0 {
		t.Errorf("the checkout's factory.toml decided the settings: %q", r.errs.String())
	}

	const link = "https://bucket.invalid/records/progress/demo-1-sample/snapshots/1797178599972.md?"
	r := &run{bucket: logtest.New("records/progress/demo-1-sample/entries/1-S-r-aaaaaa.md", "note\n")}
	if code := r.app("").run([]string{"link", "demo-1-sample", "--config", filepath.Join(dir, "factory.toml")}); code != 0 || !strings.HasPrefix(r.out.String(), link) || r.errs.Len() != 0 {
		t.Errorf("link: exit %d, out %q, err %q", code, r.out.String(), r.errs.String())
	}
	r = &run{bucket: logtest.New("records/progress/demo-1-sample/entries/1-S-r-aaaaaa.md", "note\n")}
	r.bucket.FailPut = true
	if code := r.app("").run([]string{"link", "demo-1-sample", "--config", filepath.Join(dir, "factory.toml")}); code != 1 || r.out.Len() != 0 || strings.Contains(r.errs.String(), "signature") || strings.Contains(r.errs.String(), "https://") {
		t.Errorf("a link that could not be stored: exit %d, out %q, err %q", code, r.out.String(), r.errs.String())
	}
	r = &run{bucket: logtest.New()}
	if code := r.app("").run([]string{"link", "demo-1-sample", "--config", filepath.Join(dir, "factory.toml")}); code != 0 || r.out.Len() != 0 {
		t.Errorf("a plan with no notes: exit %d, out %q", code, r.out.String())
	}
	r = &run{}
	if code := r.app("").run([]string{"--version"}); code != 0 || !strings.HasPrefix(r.out.String(), "progress v") || !strings.HasSuffix(r.out.String(), " (efiongs-fomo (devel))\n") {
		t.Errorf("version %q", r.out.String())
	}
}
