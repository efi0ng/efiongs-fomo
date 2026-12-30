package daemon

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func reviewsToml(kind, dir string, repos ...string) string {
	text := "\n[reviews]\nkind = \"" + kind + "\"\ndir = \"" + dir + "\"\nprogress = [\"/bin/progress\", \"link\"]\n"
	for _, name := range repos {
		text += "\n[[reviews.repo]]\nname = \"" + name + "\"\nconfig = \"review.toml\"\ntemplate = \"docs/t.md\"\nclient_id = \"Iv1.fake\"\nkey_file = \"/etc/app.pem\"\n"
	}
	return text
}

// The [reviews] table: a bad one is refused by name and a sound one loads; a repository, a job kind or a folder two
// daemons share is refused by `check`.
func TestTheReviewsTableIsCheckedAndARepositoryOfTwoDaemonsIsRefused(t *testing.T) {
	w := projectToml("acme/widgets", "w")
	sound := reviewsToml("review", "/srv/rev", "acme/widgets", "acme/docs")
	for name, c := range map[string]struct{ text, want string }{
		"no repository":     {w + reviewsToml("review", "/srv/rev"), "[reviews] lists no [[reviews.repo]]"},
		"no progress":       {w + strings.Replace(sound, "progress = [\"/bin/progress\", \"link\"]\n", "", 1), "[reviews] progress is missing"},
		"unusable kind":     {w + reviewsToml("Review Kind", "/srv/rev", "acme/docs"), `[reviews] kind "Review Kind"`},
		"no key file":       {w + strings.Replace(sound, "key_file = \"/etc/app.pem\"\n", "", 1), "key_file is missing or empty"},
		"empty model key":   {w + strings.Replace(sound, "key_file = \"/etc/app.pem\"\n", "key_file = \"/etc/app.pem\"\nmodel_key_secret = \"\"\n", 1), "model_key_secret is empty"},
		"empty, other case": {w + strings.Replace(sound, "key_file = \"/etc/app.pem\"\n", "key_file = \"/etc/app.pem\"\nModel_Key_Secret = \"\"\n", 1), "model_key_secret is empty"},
		"bad name":          {w + reviewsToml("review", "/srv/rev", "docs"), "name is owner/name"},
		"listed twice":      {w + reviewsToml("review", "/srv/rev", "acme/docs", "Acme/Docs"), "the repository is listed twice"},
		"bad mark":          {w + sound + "\n[reviews.marks]\ndev-bot = \"x[bot]\"\n", `[reviews.marks] "dev-bot"`},
		"unknown key":       {w + sound + "colour = \"red\"\n", "unknown key reviews.repo.colour"},
		"bad template_from": {w + strings.Replace(sound, "template = \"docs/t.md\"\n", "template = \"docs/t.md\"\ntemplate_from = \"nowhere\"\n", 1), "template_from is owner/name"},
	} {
		path := filepath.Join(t.TempDir(), "d.toml")
		write(t, path, "dir = \"/srv/d\"\n"+goodJobs+c.text)
		if _, err := LoadFile(path); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want it to say %q", name, err, c.want)
		}
	}
	loaded := files(t, map[string]string{"a": w + sound + "\n[reviews.marks]\nDEV_BOT = \"x[bot]\"\n"})
	if r := loaded[0].Host.Reviews; r == nil || r.Marks["DEV_BOT"] != "x[bot]" || r.Kind != "review" || len(r.Repos) != 2 || r.Repos[1].TemplateFrom != "" || r.Progress[0] != "/bin/progress" {
		t.Fatalf("a sound table: %+v", loaded[0].Host.Reviews)
	}
	g := projectToml("acme/gadgets", "g")
	got := strings.Join(Refusals(files(t, map[string]string{"a": w + sound, "b": g + reviewsToml("review", "/srv/rev", "ACME/docs")})), "\n")
	for _, want := range []string{"review repository acme/docs is shared by a and b", "job kind review is shared by a: reviews and b: reviews"} {
		if !strings.Contains(got, want) {
			t.Errorf("refusals %q lack %q", got, want)
		}
	}
	if got := Refusals(files(t, map[string]string{"a": w + sound, "b": g + reviewsToml("review-b", "/srv/revb", "acme/other")})); len(got) != 0 {
		t.Errorf("two desks over different repositories refused: %v", got)
	}
}

// The desk's job logs are kept in the log store, so a [reviews] table with no [logstore] is refused by name, as a schedule is.
func TestAReviewsTableWithNoLogStoreIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d.toml")
	write(t, path, "dir = \"/srv/d\"\n"+goodJobs+projectToml("acme/widgets", "w")+reviewsToml("review", "/srv/rev", "acme/widgets"))
	if _, err := LoadFile(path); err == nil || !strings.Contains(err.Error(), "[reviews] needs the daemon's [logstore]") {
		t.Errorf("error %v, want it to say the [reviews] table needs the [logstore]", err)
	}
}

// The desk runs also when no project's loop can, and the daemon ends with 1 only when neither can.
func TestTheDeskRunsWhenNoProjectCanAndTheDaemonEndsWithOneOnlyWhenNeitherCan(t *testing.T) {
	log := &said{}
	only := daemonOf(t, log, map[string]func() (Wiring, error){repoA.Repo: badCredentials, repoB.Repo: badCredentials})
	var ran atomic.Bool
	only.Desk = func(_ context.Context, _ bool, stopping func() bool, ready func(bool)) {
		ready(true)
		ran.Store(stopping != nil)
	}
	if code := only.Run(context.Background(), true); code != 0 || !ran.Load() {
		t.Fatalf("a desk with every project failed: exit %d, ran %v", code, ran.Load())
	}
	neither := daemonOf(t, log, map[string]func() (Wiring, error){repoA.Repo: badCredentials, repoB.Repo: badCredentials})
	neither.Desk = func(_ context.Context, _ bool, _ func() bool, ready func(bool)) { ready(false) }
	if code := neither.Run(context.Background(), true); code != 1 {
		t.Fatalf("no project and no desk: exit %d, want 1", code)
	}
	crashing := daemonOf(t, log, map[string]func() (Wiring, error){repoA.Repo: badCredentials, repoB.Repo: badCredentials})
	crashing.Desk = func(context.Context, bool, func() bool, func(bool)) { panic("the desk broke") }
	if code := crashing.Run(context.Background(), true); code != 1 || !log.has("review desk: stopped, it crashed: the desk broke") {
		t.Fatalf("a desk that crashed: exit %d, %v", code, log.lines)
	}
	var out bytes.Buffer
	checked := Checker{Out: &out, Build: func(context.Context, Host, Entry) (Wiring, error) { return Wiring{Loop: newRig(t).loop}, nil },
		Desk: func(context.Context, File) ([]string, bool) { return []string{"acme/docs: not answered: x"}, false }}
	loaded := files(t, map[string]string{"a": projectToml("acme/widgets", "w") + reviewsToml("review", "/srv/rev", "acme/docs")})
	if code := checked.Check(context.Background(), loaded); code != 1 || !strings.Contains(out.String(), "review desk (daemon a): job kind review\n  acme/docs: not answered: x") {
		t.Errorf("check exit %d: %s", code, out.String())
	}
}
