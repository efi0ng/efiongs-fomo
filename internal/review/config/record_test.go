package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/review/config"
)

// Claim: no missing or ignored folder name stops a review: record_dir has a default, [store] prefix takes any value or
// none, and `review ask` accepts every record setting.
func TestARecordFolderNameNeverStopsAReview(t *testing.T) {
	const store = "[store]\nendpoint_env = \"E\"\nbucket_env = \"B\"\nkey_id_env = \"K\"\nsecret_env = \"S\"\n"
	file := func(top, git, rest string) string {
		text := strings.Replace(sprintf("harness = \"opencode\"\ncatch_dir = \"c\"\n"+top, "test = \"t\""), "record_ref = \"records\"\nrecord_folder = \"review\"\n", git, 1)
		path := filepath.Join(t.TempDir(), "review.toml")
		if err := os.WriteFile(path, []byte(text+rest), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	for _, prefix := range []string{"", `prefix = "/../x"`, `prefix = 5`, `prefix = ["a"]`} {
		c, err := config.Load(file("", "", store+prefix))
		if err != nil || c.RecordDir != config.DefaultRecordDir {
			t.Errorf("no record_dir and %q: record_dir %q, %v", prefix, c.RecordDir, err)
		}
	}
	// a [store] with only the ignored prefix asks for nothing: no variable name is needed
	if c, err := config.Load(file("", "", "[store]\nprefix = \"ci-logs/old\"\n")); err != nil || c.Store.Given() {
		t.Errorf("a [store] of only a prefix: given %v, %v", c.Store.Given(), err)
	}
	const ref, folder = "record_ref = \"records\"\n", "record_folder = \"review\"\n"
	for name, tc := range map[string]struct{ top, git, want string }{
		"a record_dir":                {`record_dir = "/mine"`, "", "/mine"},
		"none":                        {"", "", config.DefaultRecordDir},
		"a record_ref":                {"", ref + folder, config.DefaultRecordDir},
		"a record_ref with no folder": {"", ref, config.DefaultRecordDir},
		"a folder with no record_ref": {"", folder, config.DefaultRecordDir},
		"both":                        {`record_dir = "/mine"`, ref + folder, config.DefaultRecordDir},
	} {
		c, err := config.LoadAskWith(file(tc.top, tc.git, ""), nil)
		if err != nil || c.RecordDir != tc.want || c.Git.RecordRef != "" {
			t.Errorf("ask, %s: record_dir %q, record_ref %q, %v", name, c.RecordDir, c.Git.RecordRef, err)
		}
	}
}
