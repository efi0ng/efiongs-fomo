package job_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker/job"
	"github.com/efi0ng/efiongs-fomo/internal/review/result"
)

// On a central Droplet (--project) the job holds every key, so nothing of the project runs there: the word limit's
// command is given to the pass to run on its pod, and a symlink the project tracks is checked out as a plain file,
// never a way to a file of the box's.
func TestOnACentralDropletTheJobRunsNothingOfTheProject(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the project's command and link are a shell's and a symlink")
	}
	gitfixture.Isolate(t)
	ran := filepath.Join(t.TempDir(), "ran")
	r := newRig(t)
	r.files["tools/audit.toml"] = strings.Replace(auditSettings, `"printf '%s 3 100\n'"`, `"touch `+ran+`; count-words"`, 1)
	origin := gitfixture.New(t, r.files, nil)
	if err := os.Symlink(r.opts.SecretsFile, filepath.Join(origin.Main, "leak")); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "leak"}, {"commit", "-q", "-m", "link"}, {"push", "-q", "origin", "HEAD:refs/heads/master"}} {
		gitfixture.Git(t, origin.Main, args...)
	}
	project := t.TempDir()
	gitfixture.Write(t, project, "factory.toml", projectFactory+"\n[[daemon.caretaker]]\nname = \"map\"\nsettings = \"tools/audit.toml\"\npriority = \"low\"\n")
	r.opts.Project, r.opts.Target, r.opts.Settings, r.opts.Repo = project, "", "", origin.Origin
	r.realGit = job.ExecGit
	var prompt string
	r.review = func(r *rig, argv []string, _ func(string)) (int, error) {
		text, err := os.ReadFile(arg(argv, "--prompt"))
		if err != nil {
			t.Fatal(err)
		}
		prompt = string(text)
		// `review session` reads the `.env` of the folder it starts in unless told another: that is the project's clone.
		if from := arg(argv, "--settings-from"); from != filepath.Join(r.dir, "map-caretaker", "run") {
			t.Errorf("the session takes its settings from %q", from)
		}
		info, err := os.Lstat(filepath.Join(r.dir, "map-caretaker", "clone", "leak"))
		if err != nil || !info.Mode().IsRegular() {
			t.Errorf("the project's symlink in the job's clone: %v, %v", info, err)
		}
		session(r, argv, result.Result{Ran: true}, nil)
		return 0, nil
	}
	a := r.run()
	if _, err := os.Stat(ran); err == nil {
		t.Error("the project's word-limit command ran on the box")
	}
	if r.launched != 1 || !strings.Contains(prompt, "\ntouch "+ran+"; count-words docs/map/a.md\n") || strings.Contains(prompt, "body words;") {
		t.Errorf("launched %d, refused %q, the prompt:\n%s", r.launched, a.Refused, prompt)
	}
}
