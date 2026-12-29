package secretfiles_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/secretfiles"
)

// Fake values: each is looked for in what must not hold it.
const (
	appID      = "cid-111"
	trackerID  = "tid-222"
	trackerSec = "tsec 333"
	ownerName  = "owner-444"
	writeKey   = "write-555"
	readID     = "rid-666"
	readSecret = "rsec-777"
	writeID    = "wid-888"
	keyText    = "-----BEGIN KEY-----\nabc999\n-----END KEY-----"
	podKey     = "/home/agent/.secrets/app.pem"
)

// layers are local files a machine holds: the session's logins, the store's keys and an App key, with a [files] table that
// names them.
func layers(t *testing.T) config.Config {
	t.Helper()
	dir := t.TempDir()
	put := func(name, text string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	return config.Config{Files: map[string]string{
		"session_env": put("session.env", "# the session's layer\nAPP_CLIENT_ID="+appID+"\nTRACKER_ID="+trackerID+"\nTRACKER_SECRET=\""+trackerSec+"\"\nOWNER_NAME="+ownerName+"\nSTORE_WRITE_KEY="+writeKey+"\n"),
		"store_env":   put("store.env", "\ufeffSTORE_READ_ID="+readID+"\nSTORE_READ_SECRET="+readSecret+"\nSTORE_WRITE_ID="+writeID+"\n"),
		"app_key":     put("app.pem", keyText+"\n"),
		"absent":      filepath.Join(dir, "nothing.env"),
	}}
}

// today is the pod's secrets.env a project sent before this tool read local files: three logins from one layer, the read pair
// of another under the names the pod's tools read, and the App key's path on the pod; and the App key in its own file.
func today() []config.SecretFile {
	return []config.SecretFile{
		{Path: "session_env", Keys: []string{"APP_CLIENT_ID", "TRACKER_ID", "TRACKER_SECRET"}, File: "/home/agent/.secrets/secrets.env"},
		{Path: "store_env", Keys: []string{"STORE_READ_ID", "STORE_READ_SECRET"}, Rename: map[string]string{"STORE_READ_ID": "READ_ID", "STORE_READ_SECRET": "READ_SECRET"}, File: "/home/agent/.secrets/secrets.env"},
		{Set: map[string]string{"APP_KEY_PATH": podKey}, File: "/home/agent/.secrets/secrets.env"},
		{Path: "app_key", File: podKey},
	}
}

func build(c config.Config) ([]secretfiles.File, []string, error) {
	return secretfiles.Build(c, func(string) string { return "" })
}

// None of the values that must stay out is in the text.
func holds(text string, values ...string) string {
	for _, v := range values {
		if strings.Contains(text, v) {
			return v
		}
	}
	return ""
}

// Local files in layers make the pod's secrets.env of today: only the keys asked for, two renamed, a pod path set, in the
// order the entries name them, with the App key as its own file; nothing the entries do not name is in a file or a note.
func TestLayeredLocalFilesMakeThePodFilesOfToday(t *testing.T) {
	c := layers(t)
	c.SecretFiles = today()
	files, notes, err := build(c)
	if err != nil {
		t.Fatal(err)
	}
	want := "APP_CLIENT_ID=" + appID + "\nTRACKER_ID=" + trackerID + "\nTRACKER_SECRET=\"" + trackerSec + "\"\nREAD_ID=" + readID + "\nREAD_SECRET=" + readSecret + "\nAPP_KEY_PATH=" + podKey
	if len(files) != 2 || files[0].Path != "/home/agent/.secrets/secrets.env" || files[0].Text != want || files[1].Path != podKey || files[1].Text != keyText {
		t.Fatalf("files:\n%q", files)
	}
	var all strings.Builder
	for _, f := range files {
		all.WriteString(f.Text)
	}
	if v := holds(all.String(), ownerName, writeKey, writeID, "STORE_READ", "STORE_WRITE", "OWNER_NAME"); v != "" || len(notes) != 0 {
		t.Errorf("the payload holds %q (notes %q)", v, notes)
	}
}

// The caller's variable still makes a file whole; an empty one is refused naming the variable.
func TestAnEnvironmentVariableIsStillAWholeFile(t *testing.T) {
	c := config.Config{SecretFiles: []config.SecretFile{{Env: "TOKEN", File: "/home/agent/.secrets/token"}}}
	files, _, err := secretfiles.Build(c, func(string) string { return "tok-123" })
	if err != nil || len(files) != 1 || files[0].Text != "tok-123" {
		t.Fatalf("%v, %q", err, files)
	}
	if _, _, err := build(c); err == nil || !strings.Contains(err.Error(), "TOKEN must be set") {
		t.Errorf("empty: %v", err)
	}
}

// An optional file that is absent or empty is skipped with one line naming it; one that is not optional is refused; a key
// asked for and missing is refused naming the key.
func TestAnOptionalFileMayBeAbsentAndAMissingKeyIsRefused(t *testing.T) {
	c := layers(t)
	c.SecretFiles = []config.SecretFile{{Path: "absent", Optional: true, File: "/home/agent/.secrets/x"}, {Path: "app_key", File: podKey}}
	files, notes, err := build(c)
	if err != nil || len(files) != 1 || len(notes) != 1 || !strings.Contains(notes[0], "absent") {
		t.Fatalf("optional: %v %q %q", err, files, notes)
	}
	c.SecretFiles[0].Optional = false
	if _, _, err := build(c); err == nil || !strings.Contains(err.Error(), "absent") {
		t.Errorf("not optional: %v", err)
	}
	c.SecretFiles = []config.SecretFile{{Path: "store_env", Keys: []string{"NO_SUCH_KEY"}, File: "/home/agent/.secrets/x"}}
	if _, _, err := build(c); err == nil || !strings.Contains(err.Error(), "NO_SUCH_KEY") || holds(err.Error(), readID, readSecret, writeID) != "" {
		t.Errorf("missing key: %v", err)
	}
	c.SecretFiles = []config.SecretFile{{Path: "store_env", Keys: []string{"STORE_READ_ID"}, File: "/home/agent/.secrets/x"}, {Path: "store_env", Keys: []string{"STORE_READ_ID"}, File: "/home/agent/.secrets/x"}}
	if _, _, err := build(c); err == nil || !strings.Contains(err.Error(), "STORE_READ_ID is sent twice") {
		t.Errorf("twice: %v", err)
	}
}

// A secret file named on the never-send list is refused before anything is read into a payload, by the name as written, as
// expanded or as a file name; the refusal names the file and holds no value.
func TestANeverSendFileIsRefusedByName(t *testing.T) {
	for _, listed := range []string{"session_env", "session.env", "SESSION.ENV"} {
		c := layers(t)
		c.NeverSend = config.NeverSend{Files: []string{listed}}
		c.SecretFiles = []config.SecretFile{{Path: "session_env", Keys: []string{"APP_CLIENT_ID"}, File: "/home/agent/.secrets/secrets.env"}}
		files, notes, err := build(c)
		if err == nil || !strings.Contains(err.Error(), "session_env") || !strings.Contains(err.Error(), "never-send") || files != nil || notes != nil {
			t.Errorf("%s: %v %q", listed, err, files)
			continue
		}
		if v := holds(err.Error(), appID, trackerID, trackerSec, ownerName, writeKey); v != "" {
			t.Errorf("%s: the error holds %q", listed, v)
		}
	}
}

// A sent value equal to a listed key's value in a named file is refused, under any name it is sent as, naming the entry, the
// key sent and the listed key, never a value; the same key left out by the filter is no refusal, and the payload of that
// run holds no value of the listed key.
func TestAValueEqualToAListedKeyIsRefusedAndAFilteredOneIsNot(t *testing.T) {
	c := layers(t)
	c.NeverSend = config.NeverSend{EqualTo: []config.EqualTo{{Path: "store_env", Key: "STORE_WRITE_ID"}, {Path: "session_env", Key: "STORE_WRITE_KEY"}}}
	other := filepath.Join(filepath.Dir(c.Files["store_env"]), "copy.env")
	if err := os.WriteFile(other, []byte("COPIED="+writeID+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, entry := range map[string]config.SecretFile{
		"under another name": {Path: other, Rename: map[string]string{"COPIED": "READ_ID"}, File: "/home/agent/.secrets/s.env"},
		"set as a value":     {Set: map[string]string{"NOTE": writeKey}, File: "/home/agent/.secrets/s.env"},
		"the whole text":     {Path: other, File: "/home/agent/.secrets/s.env"},
	} {
		c.SecretFiles = []config.SecretFile{entry}
		files, notes, err := build(c)
		if err == nil || !strings.Contains(err.Error(), "secret_files[0]") || !strings.Contains(err.Error(), "never goes to a pod") || files != nil || notes != nil {
			t.Errorf("%s: %v %q", name, err, files)
			continue
		}
		if v := holds(err.Error(), writeID, writeKey, readID, readSecret, appID); v != "" {
			t.Errorf("%s: the error holds %q", name, v)
		}
		if !strings.Contains(err.Error(), "STORE_WRITE_") {
			t.Errorf("%s: the error names no listed key: %v", name, err)
		}
	}
	c.SecretFiles = today()
	files, notes, err := build(c)
	if err != nil {
		t.Fatalf("the filtered run: %v", err)
	}
	for _, f := range files {
		if v := holds(f.Text, writeID, writeKey); v != "" {
			t.Errorf("the payload holds %q", v)
		}
	}
	if len(notes) != 0 {
		t.Errorf("notes %q", notes)
	}
}

// An env-var source of several lines is held to the never-send list line by line, as a local file is.
func TestAnEnvironmentVariableLineEqualToAListedKeyIsRefused(t *testing.T) {
	c := layers(t)
	c.NeverSend = config.NeverSend{EqualTo: []config.EqualTo{{Path: "session_env", Key: "STORE_WRITE_KEY"}}}
	c.SecretFiles = []config.SecretFile{{Env: "BUNDLE", File: "/home/agent/.secrets/s.env"}}
	text := "OTHER=1\nCOPY=" + writeKey + "\n"
	files, _, err := secretfiles.Build(c, func(string) string { return text })
	if err == nil || !strings.Contains(err.Error(), "never goes to a pod") || files != nil {
		t.Fatalf("%v %q", err, files)
	}
	if strings.Contains(err.Error(), writeKey) {
		t.Errorf("the error holds the value: %v", err)
	}
}

// A set value with backslashes is written so a reader of the file's own rules gets it back.
func TestASetValueWithBackslashesRoundTrips(t *testing.T) {
	for _, v := range []string{`C:\dir\file`, `ends with \`, `say "hi" \`, `a\"b`} {
		c := config.Config{SecretFiles: []config.SecretFile{{Set: map[string]string{"K": v}, File: "/home/agent/.secrets/s.env"}}}
		files, _, err := build(c)
		if err != nil || len(files) != 1 {
			t.Fatalf("%v %q", err, files)
		}
		if got, ok := secretfiles.Lookup(files[0].Text, "K"); !ok || got != v {
			t.Errorf("%q written as %q, read back as %q", v, files[0].Text, got)
		}
	}
}
