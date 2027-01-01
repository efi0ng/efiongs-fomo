package cibox

import (
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// RepoCaretaker is one [[caretaker]] of a box file: a repository whose map caretaker the central Droplet runs, with no
// landing queue and no product box. What the audit does is the repository's own ([[daemon.caretaker]] in its factory.toml).
// The repository is public: it is read over https.
type RepoCaretaker struct {
	Repo      string `toml:"repo"` // owner/name
	LogPrefix string `toml:"log_prefix"`
	// Days is the period, 0 for off; a pointer so that left out is told from 0.
	Days            *int   `toml:"days" optional:"true"`
	Session         string `toml:"session"` // the `review session` settings, a path in the repository
	ClientIDSecret  string `toml:"client_id_secret"`
	KeyFileSecret   string `toml:"key_file_secret"`
	PodCapSetting   string `toml:"pod_cap_setting" optional:"true"`
	ModelCapSetting string `toml:"model_cap_setting" optional:"true"`
}

// Job is what the entry's job needs, as a product's caretaker says it: the subscription is its only route to the model.
func (c RepoCaretaker) Job() BoxCaretaker {
	return BoxCaretaker{Session: c.Session, ClientIDSecret: c.ClientIDSecret, KeyFileSecret: c.KeyFileSecret,
		PodCapSetting: c.PodCapSetting, ModelCapSetting: c.ModelCapSetting}
}

// repoCaretakerKind begins no product's job kind.
const repoCaretakerKind = "repo-caretaker-"

var (
	notInKind = regexp.MustCompile(`[^a-z0-9-]`)
	// settingName is what may end a key file's name on the box.
	settingName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// RepoCaretakerKind is the job kind of the entry of repo. It is made from the repository's name without its owner, as
// the titles of its issues are, so no two entries may share that name.
func RepoCaretakerKind(repo string) string {
	return repoCaretakerKind + notInKind.ReplaceAllString(strings.ToLower(path.Base(repo)), "-")
}

func (f *BoxFile) validateCaretakers() error {
	repos, places, kinds := map[string]bool{}, map[string]bool{}, map[string]string{}
	for _, p := range f.Products {
		repos[strings.ToLower(p.Repo)], places[path.Clean(p.LogPrefix)] = true, true
	}
	for _, c := range f.Caretakers {
		kind := RepoCaretakerKind(c.Repo)
		switch {
		case !ownerName.MatchString(c.Repo) || dots(path.Dir(c.Repo)) || dots(path.Base(c.Repo)): // the copy's folder is made from it
			return fmt.Errorf("caretaker.repo %q is not owner/name", c.Repo)
		case repos[strings.ToLower(c.Repo)]:
			return fmt.Errorf("caretaker.repo %q is already a product or a caretaker of this file", c.Repo)
		case kinds[kind] != "":
			return fmt.Errorf("caretaker.repo %q cannot be told from %q: the job kind and the issue titles take the name without its owner", c.Repo, kinds[kind])
		case len(kind) > maxKind:
			return fmt.Errorf("caretaker.repo %q: the name is over %d characters, too long for its job kind", c.Repo, maxKind-len(repoCaretakerKind))
		case !filepath.IsLocal(filepath.FromSlash(c.LogPrefix)):
			return fmt.Errorf("caretaker.log_prefix %q must be a place inside the log store", c.LogPrefix)
		case places[path.Clean(c.LogPrefix)]:
			return fmt.Errorf("caretaker.log_prefix %q is already taken: each repository has its own place", c.LogPrefix)
		case c.Days == nil:
			return fmt.Errorf("caretaker.days is missing (%s): 0 turns the entry off", c.Repo)
		case *c.Days < 0:
			return fmt.Errorf("caretaker.days is %d, a whole number of days from 0", *c.Days)
		case !settingName.MatchString(c.KeyFileSecret):
			return fmt.Errorf("caretaker.key_file_secret %q is not a setting's name", c.KeyFileSecret)
		}
		job := c.Job()
		if err := job.validate(f, "caretaker"); err != nil {
			return fmt.Errorf("caretaker %s: %w", c.Repo, err)
		}
		repos[strings.ToLower(c.Repo)], places[path.Clean(c.LogPrefix)], kinds[kind] = true, true, c.Repo
	}
	return nil
}

// caretakerJobs are the file's caretakers, the products' and the entries'.
func (f *BoxFile) caretakerJobs() []BoxCaretaker {
	var jobs []BoxCaretaker
	for _, p := range f.Products {
		if p.Caretaker != nil {
			jobs = append(jobs, *p.Caretaker)
		}
	}
	for _, c := range f.Caretakers {
		jobs = append(jobs, c.Job())
	}
	return jobs
}

// Caretakers are the map caretaker jobs a central Droplet runs, none on a product box.
func (b *Box) Caretakers() []BoxCaretaker {
	if b.Central == nil {
		return nil
	}
	return b.Central.caretakerJobs()
}

func caretakerJob(kind string) Job {
	return Job{Name: kind, Kind: JobMapCaretaker, TimeLimitSeconds: caretakerLimitSeconds}
}

// CaretakerFolders is where an entry's folders are.
func (b *Box) CaretakerFolders(c RepoCaretaker) ProductFolders {
	return foldersAt(path.Join(b.Folders.Home, "caretakers", c.Repo))
}

// PublicCloneURL is where a central Droplet clones a caretaker entry's repository from, with no credential.
func PublicCloneURL(repo string) string { return "https://github.com/" + repo + ".git" }

// KeyFile is one caretaker App's key: the setting that names its file on this computer and its place on the box.
type KeyFile struct{ Setting, OnBox string }

// CaretakerKeys are the caretaker Apps' key files a central Droplet holds, none on a product box: one for each setting
// that names one, however many caretakers share it, since the box's secrets file gives a setting one path.
func (b *Box) CaretakerKeys() []KeyFile {
	if b.Central == nil {
		return nil
	}
	var keys []KeyFile
	seen := map[string]bool{}
	add := func(setting, onBox string) {
		if !seen[setting] {
			keys, seen[setting] = append(keys, KeyFile{setting, onBox}), true
		}
	}
	for _, p := range b.Central.Products {
		if p.Caretaker != nil {
			add(p.Caretaker.KeyFileSecret, b.CaretakerKeyOf(p))
		}
	}
	for _, c := range b.Central.Caretakers {
		// The dot keeps it apart from a product's: no box name has one.
		add(c.KeyFileSecret, path.Join(b.Folders.Home, "github-app-caretaker."+c.KeyFileSecret+".pem"))
	}
	return keys
}

// CaretakerKeyOf is the place of p's caretaker App key on a central Droplet, where p is the first to name its setting.
func (b *Box) CaretakerKeyOf(p Product) string {
	return path.Join(b.Folders.Home, "github-app-caretaker-"+p.Box+".pem")
}
