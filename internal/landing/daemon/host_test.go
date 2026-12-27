package daemon

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

var folderPath = regexp.MustCompile(`/srv[\w/]*`)

const goodJobs = "[jobs]\nrunner = \"/bin/job-runner\"\nconfig = \"/etc/jobs.toml\"\ncredentials = \"/etc/jobs.creds\"\n"

// goodHost is what a file with a project needs beside it: the job service, and the log store a box's records are in.
const goodHost = goodJobs + logStore

func projectToml(repo, name string) string {
	return "\n[[project]]\nrepo = \"" + repo + "\"\ncheckout = \"/srv/" + name + "/release\"\ndir = \"/srv/" + name + "\"\nwork = \"/srv/" + name + "/work\"\n" +
		"job_kind = \"" + name + "-test\"\nlog_prefix = \"" + name + "\"\nclient_id = \"Iv1.fake\"\nkey_file = \"/etc/" + name + ".pem\"\nbox = \"" + name + "-box\"\n"
}

func daemonFile(t *testing.T, dir, name, dirKey, text string) string {
	t.Helper()
	path := filepath.Join(dir, name+".toml")
	write(t, path, "dir = \""+dirKey+"\"\n"+goodHost+text)
	return path
}

// An unknown key and a missing or empty one are refused by name, in every table.
func TestADaemonFileWithAnUnknownMissingOrEmptyKeyIsRefusedByName(t *testing.T) {
	cut := func(s, line string) string { return strings.Replace(s, line, "", 1) }
	for name, c := range map[string]struct{ text, want string }{
		"unknown project key": {goodJobs + projectToml("acme/widgets", "w") + "colour = \"red\"\n", "unknown key project.colour"},
		"unknown top key":     {"flavour = 1\n" + goodJobs + projectToml("acme/widgets", "w"), "unknown key flavour"},
		"missing project key": {goodJobs + cut(projectToml("acme/widgets", "w"), "job_kind = \"w-test\"\n"), "job_kind is missing"},
		"missing second":      {goodJobs + projectToml("acme/widgets", "w") + cut(projectToml("acme/gadgets", "g"), "log_prefix = \"g\"\n"), "[[project]] 2 (acme/gadgets): log_prefix is missing"},
		"empty project key":   {goodJobs + strings.Replace(projectToml("acme/widgets", "w"), `key_file = "/etc/w.pem"`, `key_file = ""`, 1), "key_file is empty"},
		"missing jobs key":    {strings.Replace(goodJobs, "config = \"/etc/jobs.toml\"\n", "", 1) + projectToml("acme/widgets", "w"), "[jobs] config is missing"},
		"no project":          {goodJobs, "lists no [[project]]"},
		"no box":              {goodHost + cut(projectToml("acme/widgets", "w"), "box = \"w-box\"\n"), "[[project]] 1 (acme/widgets): box is missing"},
		"empty logstore":      {goodJobs + "[logstore]\nprogram = \"\"\nconfig = \"/c\"\n" + projectToml("acme/widgets", "w"), "[logstore] needs program and config"},
		"unknown logstore":    {goodJobs + "[logstore]\nprogram = \"/p\"\nconfig = \"/c\"\nbucket = \"b\"\n" + projectToml("acme/widgets", "w"), "unknown key logstore.bucket"},
	} {
		path := filepath.Join(t.TempDir(), "d.toml")
		write(t, path, "dir = \"/srv/d\"\n"+c.text)
		if _, err := LoadFile(path); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want it to say %q", name, err, c.want)
		}
	}
	path := filepath.Join(t.TempDir(), "d.toml")
	write(t, path, "dir = \"/srv/d\"\n"+goodHost+projectToml("acme/widgets", "w"))
	if f, err := LoadFile(path); err != nil || f.Name != "d" || len(f.Host.Projects) != 1 || f.Host.Projects[0].Box != "w-box" {
		t.Fatalf("a sound file: %+v, %v", f, err)
	}
	write(t, path, "dir = \"/srv/d\"\n"+goodJobs+"[logstore]\nprogram = \"/p\"\nconfig = \"/c\"\nsecrets = [\"/s\"]\n"+projectToml("acme/widgets", "w"))
	if f, err := LoadFile(path); err != nil || f.Host.LogStore == nil || f.Host.LogStore.Secrets[0] != "/s" {
		t.Fatalf("a file with a log store: %+v, %v", f, err)
	}
}

func files(t *testing.T, daemons map[string]string) []File {
	t.Helper()
	folder := t.TempDir()
	for name, body := range daemons {
		daemonFile(t, folder, name, "/srv/"+name, body)
	}
	loaded, err := LoadFolder(folder)
	if err != nil {
		t.Fatal(err)
	}
	return loaded
}

// Claim 4: check refuses a project listed twice and a shared folder, job kind or log store place, inside one daemon's
// file and across two, each by name.
func TestTheRefusalsNameAProjectListedTwiceAndAnySharedFolderJobKindOrLogStorePlace(t *testing.T) {
	w, g := projectToml("acme/widgets", "w"), projectToml("acme/gadgets", "g")
	for name, c := range map[string]struct {
		daemons map[string]string
		want    string
	}{
		"twice in a file":    {map[string]string{"a": w + w}, "project acme/widgets is listed twice (in a and a)"},
		"twice across files": {map[string]string{"a": w, "b": strings.Replace(w, "acme/widgets", "Acme/Widgets", 1)}, "project acme/widgets is listed twice (in a and b)"},
		"folder in a file":   {map[string]string{"a": w + strings.Replace(g, "/srv/g/work", "/srv/w/work", 1)}, "folder /srv/w/work is shared by a: acme/widgets and a: acme/gadgets"},
		"folder across":      {map[string]string{"a": w, "b": strings.Replace(g, "/srv/g\"", "/srv/w/\"", 1)}, "folder /srv/w is shared by a: acme/widgets and b: acme/gadgets"},
		"daemon's own":       {map[string]string{"a": w, "b": strings.Replace(g, "/srv/g\"", "/srv/a\"", 1)}, "folder /srv/a is shared by a (its folder) and b: acme/gadgets"},
		"kind in a file":     {map[string]string{"a": w + strings.Replace(g, "g-test", "w-test", 1)}, "job kind w-test is shared by a: acme/widgets and a: acme/gadgets"},
		"kind across":        {map[string]string{"a": w, "b": strings.Replace(g, "g-test", "w-test", 1)}, "job kind w-test is shared by a: acme/widgets and b: acme/gadgets"},
		"place in a file":    {map[string]string{"a": w + strings.Replace(g, "log_prefix = \"g\"", "log_prefix = \"w\"", 1)}, "log store place w is shared by a: acme/widgets and a: acme/gadgets"},
		"place across":       {map[string]string{"a": w, "b": strings.Replace(g, "log_prefix = \"g\"", "log_prefix = \"w\"", 1)}, "log store place w is shared by a: acme/widgets and b: acme/gadgets"},
		"place aliased":      {map[string]string{"a": w, "b": strings.Replace(g, "log_prefix = \"g\"", "log_prefix = \"./w/.\"", 1)}, "log store place w is shared by a: acme/widgets and b: acme/gadgets"},
	} {
		want := folderPath.ReplaceAllStringFunc(c.want, filepath.FromSlash) // the refusal names a folder as the system writes it
		if got := strings.Join(Refusals(files(t, c.daemons)), "\n"); !strings.Contains(got, want) {
			t.Errorf("%s: refusals %q, want %q", name, got, want)
		}
	}
	if got := Refusals(files(t, map[string]string{"a": w, "b": g})); len(got) != 0 {
		t.Fatalf("two sound projects refused: %v", got)
	}
}

// snapshot lists every file under the folders, with its size, so a write of any kind shows.
func snapshot(t *testing.T, roots ...string) []string {
	t.Helper()
	var seen []string
	for _, root := range roots {
		_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err == nil {
				seen = append(seen, path+" "+info.ModTime().String()+" "+fmt.Sprint(info.Size()))
			}
			return nil
		})
	}
	return seen
}

// Claim 3 and 4: check prints who serves what, the open pull requests and the next step, refuses the mistakes by name
// and exits 1, and writes nothing to GitHub, the job service or the disk.
func TestCheckPrintsWhatWouldBeDoneAndWritesNothing(t *testing.T) {
	r := newRig(t)
	r.gh.open = []githubapp.Pull{approved(7, head7)}
	w, g := projectToml("acme/widgets", "w"), projectToml("acme/gadgets", "g")
	loaded := files(t, map[string]string{"a": w, "b": strings.Replace(g, "g-test", "w-test", 1)})
	before := snapshot(t, r.dir)
	var out bytes.Buffer
	build := func(_ context.Context, _ Host, e Entry) (Wiring, error) {
		if e.Repo == "acme/gadgets" {
			return Wiring{}, os.ErrPermission
		}
		return Wiring{Loop: r.loop, Verify: func(context.Context) error { return nil }}, nil
	}
	code := Checker{Build: build, Out: &out, Notes: func([]File) []string { return []string{"the seam for self-update"} }}.Check(context.Background(), loaded)
	text := out.String()
	for _, want := range []string{
		"daemon a (", "serves acme/widgets", "daemon b (", "serves acme/gadgets",
		"refused: job kind w-test is shared by a: acme/widgets and b: acme/gadgets",
		"open pull requests: 1", "#7 wip/plan-7", "next: test #7",
		"check failed: permission denied", "note: the seam for self-update",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the report lacks %q:\n%s", want, text)
		}
	}
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if len(r.jobs.started) != 0 || len(r.gh.statuses) != 0 || len(r.gh.comments) != 0 || len(r.gh.updates) != 0 {
		t.Errorf("check wrote: jobs %v statuses %v comments %v updates %v", r.jobs.started, r.gh.statuses, r.gh.comments, r.gh.updates)
	}
	if after := snapshot(t, r.dir); strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Errorf("check changed the disk:\nbefore %v\nafter %v", before, after)
	}
}
