package pages

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
)

const base = "https://pages.example"

// trial is a project folder whose settings name a local bare repository.
type trial struct {
	t       *testing.T
	root    string // temporary folder holding the bare repository, the project and the pages to publish
	bare    string
	project string
	client  *Client
}

func newTrial(t *testing.T) *trial {
	t.Helper()
	gitfixture.Isolate(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tr := &trial{t: t, root: root, bare: filepath.Join(root, "pages.git"), project: filepath.Join(root, "project")}
	gitfixture.Git(t, root, "init", "--bare", "-b", "main", tr.bare)
	if err := os.MkdirAll(tr.project, 0o755); err != nil {
		t.Fatal(err)
	}
	tr.settings(`team = "TST"` + "\nrepository = '" + filepath.ToSlash(tr.bare) + "'\nbase = \"" + base + "/\"\n")
	tr.client = &Client{Dir: tr.project, Env: machine(t)}
	return tr
}

func (tr *trial) settings(text string) {
	tr.t.Helper()
	gitfixture.Write(tr.t, tr.project, SettingsName, text)
}

func (tr *trial) page(name, text string) string {
	tr.t.Helper()
	gitfixture.Write(tr.t, tr.root, name, text)
	return filepath.Join(tr.root, name)
}

func (tr *trial) hasMain() bool {
	return strings.Contains(gitfixture.Git(tr.t, tr.bare, "branch", "--list"), "main")
}

func (tr *trial) stored() []string {
	if !tr.hasMain() {
		return nil
	}
	return strings.Fields(gitfixture.Git(tr.t, tr.bare, "ls-tree", "-r", "--name-only", "main"))
}

func (tr *trial) commits() int {
	if !tr.hasMain() {
		return 0
	}
	n, _ := strconv.Atoi(gitfixture.Git(tr.t, tr.bare, "rev-list", "--count", "main"))
	return n
}

func (tr *trial) publish(file, to string) string {
	tr.t.Helper()
	out, err := tr.client.Publish(file, to)
	if err != nil {
		tr.t.Fatalf("publish %s: %v", to, err)
	}
	return out
}

func notPublishedWith(t *testing.T, err error, file, reason string) {
	t.Helper()
	var np *NotPublished
	if !errors.As(err, &np) {
		t.Fatalf("error %v (%T), want *NotPublished", err, err)
	}
	want, _ := filepath.EvalSymlinks(file)
	if np.Path != want || !strings.Contains(np.Reason, reason) || strings.Contains(np.Reason, "pages.example") {
		t.Errorf("not published %q at %q, want %q at %q and no link", np.Reason, np.Path, reason, want)
	}
}

func TestPublishAgainListAndRemove(t *testing.T) {
	tr := newTrial(t)
	sub := filepath.Join(tr.project, "sub") // settings are found from a folder below the project's
	os.MkdirAll(sub, 0o755)
	tr.client.Dir = sub
	report := tr.page("report.html", "<p>hi</p>")
	want := base + "/TST/TST-1/plan-report.html"
	if got := tr.publish(report, "TST-1/plan-report.html"); got != want {
		t.Fatalf("link %q, want %q", got, want)
	}
	tr.publish(report, "TST-1/plan-report.html")
	if tr.commits() != 1 {
		t.Errorf("%d commits, an unchanged page is no new commit", tr.commits())
	}
	tr.publish(tr.page("n.md", "# notes"), "TST-2/notes.md")
	all, _ := tr.client.List("")
	one, _ := tr.client.List("TST-2")
	if !reflect.DeepEqual(all, []string{want, base + "/TST/TST-2/notes.md"}) || !reflect.DeepEqual(one, []string{base + "/TST/TST-2/notes.md"}) {
		t.Errorf("list %v, list TST-2 %v", all, one)
	}
	if line, err := tr.client.Remove("TST-1/plan-report.html"); err != nil || line != "Removed "+want {
		t.Errorf("remove: %q, %v", line, err)
	}
	if !reflect.DeepEqual(tr.stored(), []string{"TST/TST-2/notes.md"}) {
		t.Errorf("stored %v", tr.stored())
	}
	var bad RequestError
	if _, err := tr.client.Remove("TST-1/plan-report.html"); !errors.As(err, &bad) {
		t.Errorf("removing a page that is gone: %v, want a request error", err)
	}
}

func TestARefusedPushIsRetriedOnTheNewerCopyAndLosesNoOtherPage(t *testing.T) {
	tr := newTrial(t)
	rival := &Client{Dir: tr.project}
	rivalPage := tr.page("rival.html", "<p>rival</p>")
	calls := 0
	tr.client.beforePush = func() {
		calls++
		if calls == 1 { // the rival's page lands between this clone and this push
			if _, err := rival.Publish(rivalPage, "TST-9/rival.html"); err != nil {
				t.Error(err)
			}
		}
	}
	tr.publish(tr.page("mine.html", "<p>mine</p>"), "TST-1/mine.html")
	if want := []string{"TST/TST-1/mine.html", "TST/TST-9/rival.html"}; !reflect.DeepEqual(tr.stored(), want) || calls != 2 {
		t.Errorf("stored %v after %d pushes, want %v after 2", tr.stored(), calls, want)
	}
}

func TestAPushFailingForAnotherReasonIsNotRetried(t *testing.T) {
	tr := newTrial(t)
	calls := 0
	tr.client.beforePush = func() { // the repository goes away after the clone
		calls++
		os.RemoveAll(tr.bare)
	}
	file := tr.page("r.html", "<p>x</p>")
	_, err := tr.client.Publish(file, "TST-1/r.html")
	notPublishedWith(t, err, file, "git push failed")
	if calls != 1 {
		t.Errorf("%d pushes, want 1", calls)
	}
}

func TestANameThatLeavesItsFolderOrIsAnotherTypeIsRefusedBeforeAnyClone(t *testing.T) {
	tr := newTrial(t)
	tr.settings("team = \"TST\"\nrepository = 'nowhere'\nbase = \"" + base + "\"\n") // a clone would fail as exit 3
	html := tr.page("a.html", "x")
	for _, to := range []string{"TST-1/../x.html", "../TST-1/x.html", "TST-1/sub/x.html", "TST-1\\x.html", "TST-1/x.html.",
		"../x.html", ".git/x.html", "TST-1/x.png", "TST-1", "TST-1/NUL.html", "lpt9/x.html"} {
		var bad RequestError
		if _, err := tr.client.Publish(html, to); !errors.As(err, &bad) {
			t.Errorf("publish to %q: %v, want a request error", to, err)
		}
	}
	var bad RequestError
	if _, err := tr.client.Publish(tr.page("a.txt", "x"), "TST-1/x.html"); !errors.As(err, &bad) {
		t.Errorf("a .txt page: %v", err)
	}
}

func TestALinkAlongTheDestinationIsNotFollowedAndNothingIsPushed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Git for Windows checks links out as plain files")
	}
	tr := newTrial(t)
	tr.publish(tr.page("a.html", "<p>original</p>"), "TST-1/a.html")
	seed := filepath.Join(tr.root, "seed")
	gitfixture.Git(t, tr.root, "clone", "--quiet", tr.bare, seed)
	os.MkdirAll(filepath.Join(seed, "TST/TST-2"), 0o755)
	os.Symlink("../TST-1/a.html", filepath.Join(seed, "TST/TST-2/alias.html"))
	os.Symlink("TST-1", filepath.Join(seed, "TST/TST-3"))
	outside := filepath.Join(tr.root, "outside")
	gitfixture.Write(t, outside, "secret.html", "<p>keep</p>")
	os.Symlink(outside, filepath.Join(seed, "TST/TST-4"))                                        // an absolute link to a folder outside the clone
	os.Symlink(filepath.Join(outside, "secret.html"), filepath.Join(seed, "TST/TST-2/out.html")) // and to a file outside
	gitfixture.Git(t, seed, "add", "-A")
	gitfixture.Git(t, seed, "commit", "--quiet", "-m", "links")
	gitfixture.Git(t, seed, "push", "--quiet", "origin", "HEAD")
	before := tr.commits()
	for _, to := range []string{"TST-2/alias.html", "TST-3/a.html"} {
		file := tr.page("other.html", "<p>overwritten</p>")
		_, err := tr.client.Publish(file, to)
		notPublishedWith(t, err, file, "link")
	}
	for _, name := range []string{"TST-2/alias.html", "TST-3/a.html", "TST-2/out.html", "TST-4/secret.html"} {
		_, err := tr.client.Remove(name)
		var np *NotPublished
		if !errors.As(err, &np) || !strings.Contains(np.Reason, "link") {
			t.Errorf("remove %s: %v, want not published because of a link", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(outside, "secret.html")); err != nil {
		t.Errorf("a remove through a link deleted the file outside the clone: %v", err)
	}
	if tr.commits() != before || gitfixture.Git(t, tr.bare, "show", "main:TST/TST-1/a.html") != "<p>original</p>" {
		t.Errorf("the page the link points at changed, or a commit was made")
	}
}

func TestListNeverReadsOutsideTheCloneThroughALinkedTeamOrIssueFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Git for Windows checks links out as plain files")
	}
	tr := newTrial(t)
	outside := filepath.Join(tr.root, "outside")
	gitfixture.Write(t, outside, "TST-1/leak.html", "x")
	seed := filepath.Join(tr.root, "seed")
	gitfixture.Git(t, tr.root, "clone", "--quiet", tr.bare, seed)
	os.Symlink(outside, filepath.Join(seed, "TST")) // the team folder is a link
	gitfixture.Git(t, seed, "add", "-A")
	gitfixture.Git(t, seed, "commit", "--quiet", "-m", "link")
	gitfixture.Git(t, seed, "push", "--quiet", "origin", "HEAD")
	for _, issue := range []string{"", "TST-1"} {
		if links, err := tr.client.List(issue); err != nil || len(links) != 0 {
			t.Errorf("list %q through a linked team folder: %v, %v", issue, links, err)
		}
	}
}

// An empty credential.helper resets git's own list, so the machine's helper (here a global one, which the test reaches
// with HOME and XDG_CONFIG_HOME, not GIT_CONFIG_GLOBAL) never sees the pages repository's credential request.
func TestTheMachinesOwnCredentialHelperIsNotAsked(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got = r.Header.Get("Authorization"); got == "" {
			w.Header().Set("WWW-Authenticate", `Basic realm="x"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	tr := newTrial(t)
	home := filepath.Join(tr.root, "home")
	gitfixture.Write(t, home, ".gitconfig", "[credential]\n\thelper = \"!printf 'username=machine\\\\npassword=MACHINE-SECRET\\\\n' #\"\n")
	for _, v := range []string{"HOME", "XDG_CONFIG_HOME", "USERPROFILE"} {
		t.Setenv(v, home)
	}
	os.Unsetenv("GIT_CONFIG_GLOBAL") // newTrial's isolation would hide the machine's file
	os.Unsetenv("GIT_CONFIG_NOSYSTEM")
	tr.settings("team = \"TST\"\nrepository = '" + srv.URL + "/r.git'\nbase = \"" + base + "\"\n") // no helper of its own
	tr.client.Publish(tr.page("r.html", "x"), "TST-1/r.html")
	if got != "" {
		t.Errorf("the server was offered the machine's credential: %q", got)
	}
}

func TestNoUsableSettingsIsNotPublishedWithThePathAndNoLink(t *testing.T) {
	tr := newTrial(t)
	file := tr.page("r.html", "x")
	bare := "repository = '" + filepath.ToSlash(tr.bare) + "'\nbase = \"" + base + "\"\n"
	for _, c := range []struct{ settings, reason string }{
		{"", "no " + SettingsName},
		{"team = \"TST\"\n", "lacks repository, base; set PAGES_REPOSITORY and PAGES_BASE in the Factory's settings.env"},
		{"team = \"a/b\"\n" + bare, "team is not a folder name"},
		{"team = \"TST\"\n" + bare + "credential_helper = 123\n", "credential_helper is not a command"},
		{"team = \"TST\"\n" + bare + "credential_helper = \"{python} {checkout}/h.py\"\n", "{python}"},
	} {
		if c.settings == "" {
			os.Remove(filepath.Join(tr.project, SettingsName))
		} else {
			tr.settings(c.settings)
		}
		out, err := tr.client.Publish(file, "TST-1/r.html")
		if out != "" {
			t.Errorf("%q: printed %q", c.reason, out)
		}
		notPublishedWith(t, err, file, c.reason)
	}
	if len(tr.stored()) != 0 {
		t.Errorf("stored %v", tr.stored())
	}
}

func TestAnIssueKeySetsTheTeamFolderAndADeviceNameTeamIsRefused(t *testing.T) {
	tr := newTrial(t)
	report := tr.page("report.html", "x")
	if got := tr.publish(report, "OTH-3/plan-report.html"); got != base+"/OTH/OTH-3/plan-report.html" {
		t.Errorf("link %q", got)
	}
	tr.publish(report, "tst-1-slug/notes.html") // no issue key: the settings file's team
	if want := []string{"OTH/OTH-3/plan-report.html", "TST/tst-1-slug/notes.html"}; !reflect.DeepEqual(tr.stored(), want) {
		t.Errorf("stored %v, want %v", tr.stored(), want)
	}
	oth, _ := tr.client.List("OTH-3")
	if !reflect.DeepEqual(oth, []string{base + "/OTH/OTH-3/plan-report.html"}) {
		t.Errorf("list OTH-3: %v", oth)
	}
	var bad RequestError
	if _, err := tr.client.Publish(report, "COM1-2/r.html"); !errors.As(err, &bad) || !strings.Contains(err.Error(), "device name") {
		t.Errorf("a device-name team: %v", err)
	}
}

func TestTheCallersGitEnvironmentIsNotUsed(t *testing.T) {
	tr := newTrial(t)
	decoy := filepath.Join(tr.root, "decoy.git")
	gitfixture.Git(t, tr.root, "init", "--bare", decoy)
	t.Setenv("GIT_DIR", decoy)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(tr.root, "other-index"))
	t.Setenv("GIT_OBJECT_DIRECTORY", filepath.Join(decoy, "objects"))
	// newTrial's identity variables would name the author if they reached git.
	t.Setenv("GIT_AUTHOR_NAME", "Owner")
	t.Setenv("GIT_COMMITTER_NAME", "Owner")
	_, err := tr.client.Publish(tr.page("r.html", "x"), "TST-1/r.html")
	for _, v := range []string{"GIT_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY"} { // the checks below use git themselves
		os.Unsetenv(v)
	}
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(tr.stored(), []string{"TST/TST-1/r.html"}) {
		t.Errorf("stored %v", tr.stored())
	}
	if _, err := os.Stat(filepath.Join(tr.root, "other-index")); err == nil {
		t.Error("the caller's index file was used")
	}
	if refs := gitfixture.Git(t, decoy, "for-each-ref"); refs != "" {
		t.Errorf("the caller's repository got refs: %s", refs)
	}
	if who := gitfixture.Git(t, tr.bare, "log", "-1", "--format=%an <%ae>"); who != "efiongs-fomo-pages <pages@localhost>" {
		t.Errorf("author %q", who)
	}
}

func TestTheHelperGetsTheCheckoutAndTracingNeverPrintsTheCredential(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got = r.Header.Get("Authorization"); got == "" {
			w.Header().Set("WWW-Authenticate", `Basic realm="x"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	tr := newTrial(t)
	// The settings folder holds a space: git's shell splits the helper unless {checkout} is quoted. cat is the
	// helper; the # keeps git's appended "get" from being a file name.
	tr.project = filepath.Join(tr.root, "a project")
	tr.client.Dir = tr.project
	os.MkdirAll(tr.project, 0o755)
	gitfixture.Write(t, tr.project, "cred.txt", "username=user\npassword=SYNTHETIC-PASSWORD\n")
	tr.settings("team = \"TST\"\nrepository = '" + srv.URL + "/r.git'\nbase = \"" + base + "\"\ncredential_helper = \"cat {checkout}/cred.txt #\"\n")
	for _, v := range []string{"GIT_TRACE", "GIT_CURL_VERBOSE", "GIT_TRACE_CURL", "GIT_TRACE_PACKET"} {
		t.Setenv(v, "1")
	}
	t.Setenv("GIT_TRACE_REDACT", "0")
	file := tr.page("r.html", "x")
	_, err := tr.client.Publish(file, "TST-1/r.html")
	notPublishedWith(t, err, file, "git clone failed")
	secret := base64.StdEncoding.EncodeToString([]byte("user:SYNTHETIC-PASSWORD"))
	if got != "Basic "+secret {
		t.Errorf("the server saw %q: the helper did not run with the checkout", got)
	}
	if reason := err.Error(); strings.Contains(reason, "SYNTHETIC-PASSWORD") || strings.Contains(reason, secret) {
		t.Errorf("the credential reached the output: %s", reason)
	}
}

func TestScrubKeepsCredentialsOutOfAnyOutput(t *testing.T) {
	s := &Settings{Helper: "echo password=HELPER-SECRET", Repository: "https://github.com/example-org/pages-test.git"}
	bare := []string{"ghs_" + strings.Repeat("0", 36), "ghp_" + strings.Repeat("a1", 18), "gho_" + strings.Repeat("b", 36),
		"ghu_" + strings.Repeat("c", 36), "github_pat_" + strings.Repeat("D1_", 20)}
	text := "fatal: https://x-token:TOKEN-IN-ADDRESS@host/r.git, helper 'echo password=HELPER-SECRET' failed\n" +
		"clone https://github.com/example-org/pages-test.git failed; GET /repos/example-org/pages-test/installation: 404\n" +
		"> authorization: Bearer abcdefgh12345\nAuthorization: Basic dXNlcjpwdw==\nremote: invalid token " + strings.Join(bare, " and ")
	shown := scrub(s, text)
	for _, secret := range append([]string{"example-org", "pages-test", "TOKEN-IN-ADDRESS", "HELPER-SECRET", "abcdefgh12345", "dXNlcjpwdw"}, bare...) {
		if strings.Contains(shown, secret[:min(len(secret), 12)]) {
			t.Errorf("%q survives in %q", secret, shown)
		}
	}
}

// machine is a machine with no settings of its own: the whole environment is what a test lists, so no real settings.env,
// .env or pointer is read.
func machine(t *testing.T, kv ...string) Env {
	t.Helper()
	return Env{Environ: append([]string{}, kv...), Home: t.TempDir(), Program: "/tools/pages"}
}

func TestAMissingRepositoryOrBaseComesFromTheFoldersOwnLookupAndAFileValueWins(t *testing.T) {
	tr := newTrial(t)
	other := filepath.Join(tr.root, "other.git")
	gitfixture.Git(t, tr.root, "init", "--bare", "-b", "main", other)
	sub := filepath.Join(tr.project, "sub")
	tr.client.Dir = sub
	// The keys are in the settings file's folder .env; the current folder's .env names a bare repository that must stay empty.
	gitfixture.Write(t, tr.project, ".env", "PAGES_REPOSITORY="+filepath.ToSlash(tr.bare)+"\nPAGES_BASE="+base+"/\n")
	gitfixture.Write(t, sub, ".env", "PAGES_REPOSITORY="+filepath.ToSlash(other)+"\nPAGES_BASE=https://decoy.example\n")
	tr.settings("team = \"TST\"\n")
	if got := tr.publish(tr.page("r.html", "x"), "TST-1/r.html"); got != base+"/TST/TST-1/r.html" {
		t.Errorf("link %q", got)
	}
	// The file names the base: it wins over the lookup's, whose repository still fills the other.
	tr.settings("team = \"TST\"\nbase = \"https://file.example\"\n")
	if got := tr.publish(tr.page("s.html", "x"), "TST-2/s.html"); got != "https://file.example/TST/TST-2/s.html" {
		t.Errorf("link %q", got)
	}
	if want := []string{"TST/TST-1/r.html", "TST/TST-2/s.html"}; !reflect.DeepEqual(tr.stored(), want) {
		t.Errorf("stored %v, want %v", tr.stored(), want)
	}
	if refs := gitfixture.Git(t, other, "for-each-ref"); refs != "" {
		t.Errorf("the current folder's .env was used: %s", refs)
	}
	// A file with every value ignores the keys.
	tr.settings("team = \"TST\"\nrepository = '" + filepath.ToSlash(tr.bare) + "'\nbase = \"https://file.example\"\n")
	tr.client.Env = machine(t, "PAGES_REPOSITORY="+filepath.ToSlash(other), "PAGES_BASE=https://decoy.example")
	tr.client.Dir = tr.project
	if got := tr.publish(tr.page("t.html", "x"), "TST-3/t.html"); got != "https://file.example/TST/TST-3/t.html" {
		t.Errorf("link %q", got)
	}
	if refs := gitfixture.Git(t, other, "for-each-ref"); refs != "" {
		t.Errorf("the keys overrode the file: %s", refs)
	}
}

func TestTheRefusalNamesTheKeysStillMissingAndNeverAValue(t *testing.T) {
	tr := newTrial(t)
	file := tr.page("r.html", "x")
	tr.settings("team = \"TST\"\n")
	tr.client.Env = machine(t, "PAGES_BASE=https://secret-host.example")
	_, err := tr.client.Publish(file, "TST-1/r.html")
	notPublishedWithValue(t, err, file, "lacks repository; set PAGES_REPOSITORY and PAGES_BASE in the Factory's settings.env", "secret-host")
	tr.client.Env = machine(t, "PAGES_REPOSITORY=secret-org/secret-repo")
	_, err = tr.client.Publish(file, "TST-1/r.html")
	notPublishedWithValue(t, err, file, "lacks base; set PAGES_REPOSITORY", "secret-org")
	// A mistyped key is refused by name, not replaced by the machine's value.
	tr.settings("team = \"TST\"\nrepository = 5\nbase = \"https://pages.example.test\"\n")
	tr.client.Env = machine(t, "PAGES_REPOSITORY=secret-org/secret-repo")
	_, err = tr.client.Publish(file, "TST-1/r.html")
	notPublishedWithValue(t, err, file, "lacks repository", "secret-org")
}

func notPublishedWithValue(t *testing.T, err error, file, reason, value string) {
	t.Helper()
	var np *NotPublished
	if !errors.As(err, &np) {
		t.Fatalf("error %v (%T), want *NotPublished", err, err)
	}
	if want, _ := filepath.EvalSymlinks(file); np.Path != want || !strings.Contains(np.Reason, reason) || strings.Contains(np.Reason, value) {
		t.Errorf("not published %q at %q, want %q at %q and no %q", np.Reason, np.Path, reason, want, value)
	}
}

func TestTheBuiltInHelperIsThePagesProgramForTheRepositoryAndIsScrubbed(t *testing.T) {
	tr := newTrial(t)
	root := filepath.ToSlash(tr.project)
	const repo = "https://github.com/example-org/pages-test.git"
	load := func(extra string) *Settings {
		t.Helper()
		tr.settings("team = \"TST\"\nrepository = \"" + repo + "\"\nbase = \"" + base + "\"\n" + extra)
		env := machine(t)
		env.Program = "/opt/my tools/pages"
		s, err := LoadWith(tr.project, env)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := load("")
	if want := "'/opt/my tools/pages' credential --repo example-org/pages-test --settings-from " + shellQuote(root); s.Helper != want {
		t.Errorf("helper %q, want %q", s.Helper, want)
	}
	if shown := scrub(s, "git failed: helper '"+s.Helper+"' died"); strings.Contains(shown, "example-org") || strings.Contains(shown, "credential") {
		t.Errorf("the helper command is in the output: %q", shown)
	}
	if got := load("credential_helper = \"cat {checkout}/c #\"\n").Helper; got != "cat "+shellQuote(root)+"/c #" {
		t.Errorf("the file's helper %q", got)
	}
	if got := load("credential_helper = false\n").Helper; got != "" {
		t.Errorf("credential_helper = false is no helper, got %q", got)
	}
}
