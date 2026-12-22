package s3

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/sigv4"
)

// A conditional create asks the bucket to refuse a key that is taken (If-None-Match: *) and reports that refusal as "not
// written", so two writers of one progress entry cannot both succeed.
func TestPutIfAbsentSendsTheConditionAndReportsATakenKey(t *testing.T) {
	var sent string
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = r.Header.Get("If-None-Match")
		w.WriteHeader(status)
	}))
	defer srv.Close()
	c, err := New(srv.URL, "logs", sigv4.Creds{KeyID: "id", Secret: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		status  int
		created bool
		fails   bool
	}{{200, true, false}, {412, false, false}, {409, false, false}, {500, false, true}} {
		status = tc.status
		created, err := c.PutIfAbsent(context.Background(), "k", strings.NewReader("x"), 1, "sha", "md5")
		if created != tc.created || (err != nil) != tc.fails || sent != "*" {
			t.Errorf("status %d: created %v, err %v, If-None-Match %q", tc.status, created, err, sent)
		}
	}
}
