package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/linear"
)

const issuesReply = `{"data":{"issues":{"nodes":[{"identifier":"ABC-1","title":"Caf` + "\u00e9" + ` \u2603","state":{"name":"Todo"},
 "labels":{"nodes":[]},"projectMilestone":null}],"pageInfo":{"hasNextPage":false,"endCursor":null}}}}`

// runWith runs the tool against a stand-in Linear on 127.0.0.1 answering status and body.
func runWith(t *testing.T, status int, body string, args ...string) (code int, out, errs string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	env := linear.NewEnv([]string{"LINEAR_API_URL=" + srv.URL}, dir, dir)
	var o, e bytes.Buffer
	code = run(args, &o, &e, env)
	return code, o.String(), e.String()
}

func TestExitCodesAndErrorLines(t *testing.T) {
	cases := []struct {
		name        string
		status      int
		body        string
		args        []string
		code        int
		errContains string
	}{
		{"success", 200, issuesReply, []string{"list", "--team", "ABC"}, 0, ""},
		{"a Linear error exits 1 with one line", 200, `{"errors":[{"message":"nope"}]}`, []string{"list", "--team", "ABC"}, 1, "error: Linear error: nope\n"},
		{"an HTTP error exits 1", 503, `x`, []string{"team", "--team", "ABC"}, 1, "error: Linear API returned HTTP 503\n"},
		{"no command exits 2", 200, "", nil, 2, "a command is needed"},
		{"an unknown command exits 2", 200, "", []string{"nope"}, 2, "unknown command"},
		{"a missing option exits 2", 200, "", []string{"list"}, 2, "--team is required"},
		{"an unknown option exits 2", 200, "", []string{"list", "--team", "A", "--bogus"}, 2, "bogus"},
		{"a missing argument exits 2", 200, "", []string{"show"}, 2, "expected 1 argument"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, out, errs := runWith(t, c.status, c.body, c.args...)
			if code != c.code || !strings.Contains(errs, c.errContains) {
				t.Errorf("exit %d, stderr %q, want exit %d containing %q", code, errs, c.code, c.errContains)
			}
			if code != 0 && out != "" {
				t.Errorf("stdout %q on failure", out)
			}
		})
	}
}

func TestOutputIsUTF8TextAndPythonStyleJSON(t *testing.T) {
	_, out, _ := runWith(t, 200, issuesReply, "list", "--team", "ABC")
	// Raw UTF-8 bytes, never a console code page: the snowman is E2 98 83.
	if out != "ABC-1  [Todo]  Caf\xc3\xa9 \xe2\x98\x83\n" {
		t.Errorf("text %q", out)
	}
	_, out, _ = runWith(t, 200, issuesReply, "--json", "list", "--team", "ABC")
	want := "[\n  {\n    \"identifier\": \"ABC-1\",\n    \"title\": \"Caf\\u00e9 \\u2603\",\n    \"state\": {\n      \"name\": \"Todo\"\n    },\n" +
		"    \"labels\": {\n      \"nodes\": []\n    },\n    \"projectMilestone\": null\n  }\n]\n"
	if out != want {
		t.Errorf("json %q", out)
	}
}

func TestVersionAndHelpNeedNoLogin(t *testing.T) {
	code, out, _ := runWith(t, 200, "", "--version")
	if code != 0 || !strings.HasPrefix(out, "linear v"+Version+" (efiongs-fomo ") || !strings.HasSuffix(out, ")\n") {
		t.Errorf("version %d %q", code, out)
	}
	code, out, _ = runWith(t, 200, "", "list", "-h")
	if code != 0 || !strings.Contains(out, "-all-pages") || !strings.Contains(out, "-open") || !strings.Contains(out, "-full") {
		t.Errorf("help %d %q", code, out)
	}
}

func TestAWriteCommandPrintsItsLineAndItsJSON(t *testing.T) {
	const reply = `{"data":{"commentCreate":{"success":true,"comment":{"id":"c1"}}}}`
	code, out, _ := runWith(t, 200, reply, "comment", "ABC-1", "hello")
	if code != 0 || out != "Commented on ABC-1\n" {
		t.Errorf("text %d %q", code, out)
	}
	code, out, _ = runWith(t, 200, reply, "--json", "comment", "ABC-1", "--body-file", "/no/such/file.md")
	if code != 1 || out != "" {
		t.Errorf("a missing file: %d %q", code, out)
	}
	_, out, _ = runWith(t, 200, reply, "--json", "comment", "ABC-1", "hello")
	if out != "{\n  \"issue\": \"ABC-1\"\n}\n" {
		t.Errorf("json %q", out)
	}
}

func TestWriteUsageErrorsExitTwoAndRefusalsExitOne(t *testing.T) {
	for _, c := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"link", "ABC-1", "https://x.test"}, 2, "--title is required"},
		{[]string{"relate", "ABC-1", "ABC-2", "--type", "bogus"}, 2, "--type must be one of blocks, duplicate, related"},
		{[]string{"create", "T"}, 2, "--team is required"},
		{[]string{"comment", "ABC-1", "a", "b"}, 2, "expected 1 to 2 argument(s), got 3"},
		{[]string{"comment", "ABC-1"}, 1, "error: give BODY or --body-file\n"},
		{[]string{"milestone", "ABC-1"}, 1, "error: give a milestone name, or --clear\n"},
		{[]string{"project-create", "N", "--team", "A", "--description", strings.Repeat("x", 256)}, 1,
			"error: the summary is 256 characters; Linear's limit is 255\n"},
	} {
		code, _, errs := runWith(t, 200, `{"data":{}}`, c.args...)
		if code != c.code || !strings.Contains(errs, c.want) {
			t.Errorf("%v: exit %d, stderr %q", c.args, code, errs)
		}
	}
	code, out, _ := runWith(t, 200, "", "create", "-h")
	if code != 0 || !strings.Contains(out, "-description-file") || !strings.Contains(out, "efiongs-fomo-prose/references/issue-writing.md") {
		t.Errorf("create help %d %q", code, out)
	}
}
