package githubapp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// A file is read on the default branch's own name, whatever the branch is called, and a reply that is not the whole file
// is refused.
func TestDefaultBranchFileIsReadOnTheDefaultBranchAndOnlyWhole(t *testing.T) {
	s := newStub(t)
	s.json("GET /repos/o/r", 200, map[string]any{"default_branch": "trunk/x"})
	text := "[github]\nmarker = \"m\"\n"
	s.route("GET /repos/o/r/contents/dir/review file.toml", func(w http.ResponseWriter, _ map[string]any) {
		body := base64.StdEncoding.EncodeToString([]byte(text))
		json.NewEncoder(w).Encode(map[string]any{"type": "file", "encoding": "base64", "content": body[:8] + "\n" + body[8:]})
	})
	s.json("GET /repos/o/r/contents/dir/big.toml", 200, map[string]any{"type": "file", "encoding": "none", "content": ""})
	c := s.client(t, ReadWrite)
	got, err := c.DefaultBranchFile(context.Background(), "dir/review file.toml")
	if err != nil || got != text {
		t.Fatalf("got %q, %v", got, err)
	}
	if target := s.requests()[len(s.requests())-1].Target; !strings.HasSuffix(target, "?ref=trunk%2Fx") {
		t.Errorf("the file was asked for as %s", target)
	}
	if _, err := c.DefaultBranchFile(context.Background(), "dir/big.toml"); err == nil || !strings.Contains(err.Error(), "not a file GitHub gave in full") {
		t.Errorf("a file GitHub did not give whole: %v", err)
	}
}
