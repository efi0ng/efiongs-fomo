package answer

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/review/config"
	"github.com/efi0ng/efiongs-fomo/internal/review/publish"
)

const setupCommand = "set -e\necho 'one' \"two\" \\n\ntrue"

// fullSettings is a repository's settings that `review run` can load, with top, git and store as its record settings.
func fullSettings(top, git, store string) string {
	return "harness = \"opencode\"\nmodel = \"m\"\nmodel_key_env = \"M\"\nssh_key_file = \"k\"\nwait_minutes = 1\nrenew_minutes = 1\nmodel_cap_usd = 2.00\npod_cap_usd = 1\nwork_dir = \"/work\"\nbase_branch = \"main\"\ncatch_dir = \"c\"\n" + top +
		"\n[model_login]\nsubject = \"models.login\"\n[pool]\nurl = \"u\"\ncredentials_file = \"c\"\n[git]\nrepo_url = \"https://example.test/acme/widgets.git\"\nauthor_name = \"a\"\nauthor_email = \"a@example.com\"\n" + git +
		"\n[store]\nendpoint_env = \"E\"\nbucket_env = \"B\"\nkey_id_env = \"K\"\nsecret_env = \"S\"\n" + store +
		"\n[github]\nmarker = \"" + marker + "\"\nlogins = [\"" + session + "\", \"" + service + "\"]\n" +
		"[commands]\nsetup = \"\"\"\n" + strings.ReplaceAll(setupCommand, `\`, `\\`) + "\"\"\"\ninstall = \"i\"\ncheck = \"c\"\nrun = \"r\"\nreport = \"p\"\ntest = \"t\"\n" +
		"[limits]\nsetup_seconds = 1\ninstall_seconds = 1\nharness_seconds = 1\ntest_seconds = 1\ntriage_seconds = 1\n"
}

// Claim: whatever a repository's settings say of records, the desk's review runs, writes and pushes nowhere but below the
// job's own folder, and the record is uploaded, scrubbed, to catching/<run id>.
func TestNoRecordSettingChoosesWhereTheDeskWritesOrUploads(t *testing.T) {
	elsewhere := filepath.ToSlash(t.TempDir())
	dir := "record_dir = \"" + elsewhere + "\""
	ref, folder := "record_ref = \"records\"\n", "record_folder = \"review\"\n"
	for name, tc := range map[string]struct {
		top, git, store string
		relative        bool // the job's folder
	}{
		"an absolute record_dir":         {top: dir},
		"no record setting":              {},
		"a relative job folder":          {relative: true},
		"a record_ref and its folder":    {git: ref + folder},
		"a record_ref with no folder":    {git: ref},
		"a folder with no record_ref":    {git: folder},
		"both":                           {top: dir, git: ref + folder},
		"other spellings":                {top: "Record_Dir = \"" + elsewhere + "\"\n" + dir, git: "RECORD_REF = \"records\"\n" + ref + "Record_Folder = \"review\"\n[Git]\nRecord_Ref = \"records\""},
		"values of the wrong type":       {top: "record_dir = 7", git: "record_ref = [\"a\"]\nrecord_folder = 1", store: "prefix = 5"},
		"another [store] prefix":         {store: "prefix = \"ci-logs/elsewhere\""},
		"a prefix that leaves the store": {store: "prefix = \"/../x\""},
	} {
		t.Run(name, func(t *testing.T) {
			w := one(t)
			w.hub().files["review.toml"] = fullSettings(tc.top, tc.git, tc.store)
			if tc.relative {
				t.Chdir(t.TempDir())
				w.job.Dir = "job"
			}
			own, err := filepath.Abs(filepath.Join(w.job.Dir, "tmp", "review", "records"))
			must(t, err)
			var loaded config.Config
			w.onReview = func(args map[string]string) {
				if loaded, err = config.Load(args["--config"]); err != nil {
					t.Errorf("review run refuses the desk's settings: %v", err)
				}
			}
			w.do()
			if len(w.reviews) != 1 {
				t.Fatalf("ran %d times: %v", len(w.reviews), w.said)
			}
			if got := publish.For(loaded, ""); got != (publish.Local{Dir: own}) {
				t.Errorf("the record goes to %#v, want only the folder %s", got, own)
			}
			if loaded.Commands.Setup != setupCommand || loaded.ModelCapUSD != 2 {
				t.Errorf("the rest of the settings changed: setup %q, cap %v", loaded.Commands.Setup, loaded.ModelCapUSD)
			}
			run := "20261219-110000-review-" + plan + "-" + head('a')[:7]
			if !slices.Equal(w.uploads, []string{"catching/" + run}) {
				t.Fatalf("uploaded %v (%v)", w.uploads, w.said)
			}
			kept, err := os.ReadFile(filepath.Join(own, run, "harness.out"))
			must(t, err)
			for _, text := range []string{string(kept), w.uploaded["catching/"+run]} {
				if strings.Contains(text, modelK) || !strings.Contains(text, "[key removed]") {
					t.Errorf("a key in the record: %q", text)
				}
			}
		})
	}
}
