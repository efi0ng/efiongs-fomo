package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/review/result"
)

// Claim: `ask --fetch` reads the record where the review desk puts it, ci-logs/catching/<run id>/, whatever the settings
// say of the prefix or of a records branch, so a paid review's record is found.
func TestAskReadsTheDesksFolderWhateverTheSettingsSay(t *testing.T) {
	data, err := json.Marshal(result.Result{RunID: "run-1", Ran: true, Published: true})
	if err != nil {
		t.Fatal(err)
	}
	bucket := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Query().Has("list-type"):
			if r.URL.Query().Get("prefix") != "ci-logs/catching/run-1/" {
				_, _ = io.WriteString(w, "<ListBucketResult></ListBucketResult>")
				return
			}
			_, _ = io.WriteString(w, "<ListBucketResult><Contents><Key>ci-logs/catching/run-1/result.json</Key><Size>1</Size></Contents></ListBucketResult>")
		case r.URL.Path == "/b/ci-logs/catching/run-1/result.json":
			_, _ = w.Write(data)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer bucket.Close()
	t.Setenv("TEST_ENDPOINT", bucket.URL)
	t.Setenv("TEST_BUCKET", "b")
	t.Setenv("TEST_KEY_ID", "id")
	t.Setenv("TEST_SECRET", "secret")
	text := strings.Replace(strings.Replace(reviewToml, "%s", "2", 1), "record_dir = \"records\"\n", "", 1)
	text = strings.Replace(text, "[git]\n", "[store]\nendpoint_env = \"TEST_ENDPOINT\"\nbucket_env = \"TEST_BUCKET\"\nkey_id_env = \"TEST_KEY_ID\"\nsecret_env = \"TEST_SECRET\"\nprefix = \"ci-logs/elsewhere\"\n[git]\nrecord_ref = \"records\"\n", 1)
	t.Chdir(t.TempDir())
	if err := os.WriteFile("review.toml", []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	if code := runMain([]string{"ask", "--config", "review.toml", "--fetch", "run-1", "--result", "r.json"}, &out, &errs); code != 0 {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	if _, err := os.Stat(filepath.Join("tmp", "review", "_records", "run-1", "result.json")); err != nil {
		t.Errorf("the local copy: %v", err)
	}
}
