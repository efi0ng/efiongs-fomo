package answer

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/reviewdesk"
	"github.com/efi0ng/efiongs-fomo/internal/review/config"
	"github.com/efi0ng/efiongs-fomo/internal/review/prmarker"
)

// prepared is what the review needs, all of it in the job's own folder and none of it from the request or the branch.
type prepared struct {
	config, review, triage string // files
	factory                string // the default branch's factory.toml, where the config's bots come from; "" for none
	checkout               string // the folder `review run` runs in: its origin is the repository, for the head check
	recordDir              string // the config's record_dir, as the config says it
	recordPrefix           string // where the record goes in the log store: the config's [store] prefix, where `review ask --fetch` reads it
}

// progressLimit is the longest the project's progress command may take.
const progressLimit = 2 * time.Minute

// prepare is the config and the two prompts, from the repository's default branch, Linear and the progress log. The error is
// a notRun: a reason fit for the pull request.
func (j *Job) prepare(ctx context.Context, it item, secrets *secretSet, say func(string)) (prepared, error) {
	repo := it.repo
	if repo.DeployKeyFile != "" {
		key, err := os.ReadFile(repo.DeployKeyFile)
		if err != nil {
			return prepared{}, notRun{public: reasonCheckout, log: fmt.Sprintf("the repository's deploy key cannot be read: %v", err)}
		}
		secrets.add(string(key))
	}
	if j.Keys != nil {
		secrets.add(j.Keys(repo.ModelKeySecret)...)
	}
	raw, err := repo.GitHub.DefaultBranchFile(ctx, repo.Config)
	if err != nil {
		return prepared{}, notRun{public: reasonSettings, log: err.Error()}
	}
	factory, _ := repo.GitHub.DefaultBranchFile(ctx, "factory.toml") // none: the settings give their own logins
	filled := prmarker.FillMarks(raw, prmarker.SessionMarks(j.Marks, factory))
	var settings struct {
		ModelLogin config.ModelLogin `toml:"model_login"`
		RecordDir  string            `toml:"record_dir"`
		Store      struct {
			Prefix string `toml:"prefix"`
		} `toml:"store"`
		Git struct {
			RepoURL string `toml:"repo_url"`
		} `toml:"git"`
	}
	if _, err := toml.Decode(filled, &settings); err != nil {
		return prepared{}, notRun{public: reasonSettings, log: "the review settings are not TOML"}
	}
	if again, err := prmarker.ReadAnswering(filled, nil, it.set.Service, factory); err != nil || again.Name != it.set.Name {
		return prepared{}, notRun{public: reasonSettings, log: "the review settings changed while the request waited"}
	}
	if !settings.ModelLogin.Set() { // without it the paid key is spent whatever the owner's paid-key switch says
		return prepared{}, notRun{public: reasonNoModelLogin}
	}
	holder := j.holder(repo.TemplateFrom, repo.Name)
	if holder == nil {
		return prepared{}, notRun{public: reasonSettings, log: "the template's repository is not in the daemon's list"}
	}
	templates, err := holder.GitHub.DefaultBranchFile(ctx, repo.Template)
	if err != nil {
		return prepared{}, notRun{public: reasonSettings, log: err.Error()}
	}
	log := j.progressText(ctx, it.req.Plan, secrets, say)
	plans, err := j.Plans()
	if err != nil {
		return prepared{}, notRun{public: reasonLinear, log: err.Error()}
	}
	review, triage, err := buildPrompts(plans, it.req.Plan, "wip/"+it.req.Plan, templates, log)
	if err != nil {
		return prepared{}, err
	}
	folder := j.promptFolder(it.req.Head)
	if err := mkdir(folder); err != nil {
		return prepared{}, err
	}
	p := prepared{recordDir: settings.RecordDir, recordPrefix: recordPrefix(settings.Store.Prefix), config: filepath.Join(folder, "review.toml"), review: filepath.Join(folder, "review.md"), triage: filepath.Join(folder, "triage.md"), factory: filepath.Join(folder, "factory.toml")}
	for path, text := range map[string]string{p.config: filled, p.review: review, p.triage: triage, p.factory: factory} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			return prepared{}, err
		}
	}
	p.checkout, err = j.checkout(ctx, repo, settings.Git.RepoURL)
	return p, err
}

// promptFolder is where a head's prompts are written: they hold the progress link, so the job removes the folder when it is done.
func (j *Job) promptFolder(head string) string { return filepath.Join(j.folder(), "prompts", head) }

func (j *Job) holder(from, name string) *reviewdesk.Repo {
	want := from
	if want == "" {
		want = name
	}
	i := slices.IndexFunc(j.Repos, func(r reviewdesk.Repo) bool { return strings.EqualFold(r.Name, want) })
	if i < 0 {
		return nil
	}
	return &j.Repos[i]
}

// progressText is what the review prompt says of the plan's private progress log: the link the project's command gave, which
// goes only into the prompt file and is removed from everything else. A plan with no entries, or a log that cannot be read,
// is one sentence instead, and the review still runs.
func (j *Job) progressText(ctx context.Context, plan string, secrets *secretSet, say func(string)) string {
	unreadable := "(the plan's progress log could not be read or written for this review: judge the branch without it)"
	if len(j.Progress) == 0 {
		return unreadable
	}
	done := j.Run(ctx, landing.Command{Argv: append(slices.Clone(j.Progress), plan), Env: os.Environ(), Timeout: progressLimit})
	if done.Err != nil || done.Code != 0 {
		for _, u := range links.FindAllString(done.Stdout+" "+done.Stderr, -1) { // a failed command may print the link it made: it is not yet known as a secret
			secrets.add(u)
		}
		say(fmt.Sprintf("the plan's progress log could not be read or written (exit %d: %v %s)", done.Code, done.Err, strings.TrimSpace(done.Stderr)))
		return unreadable
	}
	link, _, _ := strings.Cut(strings.TrimSpace(done.Stdout), "\n")
	link = strings.TrimSpace(link)
	switch u, err := url.Parse(link); {
	case link == "":
		return "(the plan has no progress log entries)"
	case err != nil || (u.Scheme != "https" && u.Scheme != "http") || strings.ContainsAny(link, " \t"):
		secrets.add(link)
		say("the plan's progress log gave no link")
		return unreadable
	}
	secrets.add(link)
	return link + " (the entries its sessions wrote, in time order; the link works 24 hours without a key)"
}

var links = regexp.MustCompile(`https?://[^\s"')]+`)

// checkout is the folder `review run` runs in: a git folder of the job's own whose origin is the repository, so the run can
// check the head before it leases a pod. The pod clones from the config's own URL. A repository with its own deploy key
// is read with it, not with the key of the daemon user's git settings.
func (j *Job) checkout(ctx context.Context, repo *reviewdesk.Repo, repoURL string) (string, error) {
	folder, err := j.originFolder(ctx, repo.Name, repoURL)
	if err != nil || repo.SSHCommand == "" {
		return folder, err
	}
	if code, out := j.Git(ctx, folder, "config", "core.sshCommand", repo.SSHCommand); code != 0 {
		return "", notRun{public: reasonCheckout, log: "git config core.sshCommand failed: " + out}
	}
	return folder, nil
}

// originFolder is the job's git folder of the repository name, its origin repoURL (else the repository on github.com).
func (j *Job) originFolder(ctx context.Context, name, repoURL string) (string, error) {
	folder := filepath.Join(j.folder(), "checkouts", strings.ReplaceAll(name, "/", "_"))
	if repoURL == "" {
		repoURL = "https://github.com/" + name + ".git"
	}
	if _, err := os.Stat(filepath.Join(folder, ".git")); err == nil {
		// a folder another repository (or an earlier URL of this one) made is not this repository's: made again
		if code, out := j.Git(ctx, folder, "remote", "get-url", "origin"); code == 0 && strings.TrimSpace(out) == repoURL {
			return folder, nil
		}
		if err := os.RemoveAll(folder); err != nil {
			return "", err
		}
	}
	if err := mkdir(folder); err != nil {
		return "", err
	}
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", repoURL}} {
		if code, out := j.Git(ctx, folder, args...); code != 0 {
			return "", notRun{public: reasonCheckout, log: fmt.Sprintf("git %s failed: %s", args[0], out)}
		}
	}
	return folder, nil
}

// bucketFolder is the folder of the bucket the log store keeps its objects in: a config's [store] prefix names it too.
const bucketFolder = "ci-logs/"

// recordPrefix is where a record goes in the log store: the repository's [store] prefix below the bucket's folder, which is
// where `review ask --fetch` reads it; DefaultRecordPrefix when the config names none.
func recordPrefix(configured string) string {
	if prefix := strings.Trim(strings.TrimPrefix(configured, bucketFolder), "/"); strings.HasPrefix(configured, bucketFolder) && prefix != "" {
		return prefix
	}
	return DefaultRecordPrefix
}
