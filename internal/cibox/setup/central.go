package setup

import (
	"cmp"
	"fmt"
	"path"
	"slices"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

// What the set-up does differently for a central Droplet. Its products' repositories are data: each has a copy the
// daemon reads and a clone the daemon works in, and nothing in either runs. As root the set-up reads none of them.

// centralEntries are the daemon's [[project]] tables: one for each product of the box file, with its own folders, job
// kind and place in the log store, the product box that runs its code, its caretaker's schedule where it has one, and
// the periods of the suite and checks the daemon takes from the product's copy.
func (l layout) centralEntries(clientID string, settings map[string]string) []daemon.Entry {
	periods := map[string]int{}
	for name := range settings {
		if daemon.IsPeriodSetting(name) && !cibox.IsCaretakerSetting(name) {
			if days, note := cibox.Period(settings, name); note == "" { // an empty or unreadable value chose no period: off
				periods[name] = days
			}
		}
	}
	var entries []daemon.Entry
	for _, p := range l.Central.Products {
		f := l.ProductFolders(p)
		entry := daemon.Entry{
			Repo: p.Repo, Checkout: f.Copy, Dir: f.Queue, Work: f.Work, JobKind: cibox.TestKind(p), LogPrefix: p.LogPrefix,
			ClientID: clientID, KeyFile: l.appKey(), Box: p.Box, Periods: periods,
		}
		if days, _ := cibox.Period(settings, cibox.CaretakerSetting(cibox.MapCaretakerName)); p.Caretaker != nil && days > 0 {
			entry.Schedule = []daemon.Schedule{{Name: cibox.CaretakerSweep, Kind: cibox.CaretakerKind(p), Days: days, Task: daemon.TaskAudit}}
		}
		entries = append(entries, entry)
	}
	return entries
}

// centralReviewRepos are the box file's repositories for the review desk, each with its own deploy key where it has one,
// and its own model key's name, else the shared one.
func (l layout) centralReviewRepos(clientID string) []daemon.ReviewRepo {
	var repos []daemon.ReviewRepo
	for _, r := range l.Central.Review.Repos {
		repo := daemon.ReviewRepo{Name: r.Name, Config: r.Config, Template: r.Template, TemplateFrom: r.TemplateFrom, ClientID: clientID, KeyFile: l.appKey()}
		repo.ModelKeySecret = cmp.Or(r.ModelKeySecret, l.Central.Review.ModelKeySecret)
		if k, ok := l.ReviewKey(r); ok {
			repo.DeployKeyFile, repo.SSHCommand = k.Key, l.SSHCommandFor(k.Key)
		}
		repos = append(repos, repo)
	}
	return repos
}

// caretakerCommand is the job of the caretaker whose kind is job, a [[caretaker]] entry's or a product's: the daemon's
// user reads the target and the audit's settings from the repository's copy when the job runs. The schedule adds the run's
// id and the card. An entry's repository is public, so its job is given no deploy key.
func (l layout) caretakerCommand(job string) []string {
	for _, c := range l.Central.Caretakers {
		if cibox.RepoCaretakerKind(c.Repo) == job {
			return l.caretakerArgv(l.CaretakerFolders(c), cibox.PublicCloneURL(c.Repo), c.Job(), "")
		}
	}
	i := slices.IndexFunc(l.Central.Products, func(p cibox.Product) bool { return cibox.CaretakerKind(p) == job })
	p := l.Central.Products[i]
	return l.caretakerArgv(l.ProductFolders(p), cibox.CloneURL(p.Repo), *p.Caretaker, l.RepoKey(p).Key)
}

func (l layout) caretakerArgv(f cibox.ProductFolders, repo string, c cibox.BoxCaretaker, deployKey string) []string {
	argv := []string{l.Program(programMapCaretaker), "run", "--dir", f.Queue, "--project", f.Copy, "--repo", repo, "--session", c.Session,
		"--secrets", l.SecretsFile(), "--client-id-secret", c.ClientIDSecret, "--key-file-secret", c.KeyFileSecret,
		"--review", l.Program(programReview), "--pool-login", l.CredsDir()}
	if deployKey != "" {
		argv = append(argv, "--deploy-key-file", deployKey)
	}
	argv = append(argv, "--release-from", l.Folders.App)
	return withOptional(argv, [][2]string{{"--model-key-secret", c.ModelKeySecret}, {"--pod-cap-env", c.PodCapSetting}, {"--model-cap-env", c.ModelCapSetting}})
}

// centralCaretakers are the daemon's [[caretaker]] tables: one for each entry of the box file, its period its own.
func (l layout) centralCaretakers(clientID string) []daemon.CaretakerEntry {
	var entries []daemon.CaretakerEntry
	for _, c := range l.Central.Caretakers {
		f := l.CaretakerFolders(c)
		entries = append(entries, daemon.CaretakerEntry{
			Repo: c.Repo, Checkout: f.Copy, Dir: f.Queue, Work: f.Work, LogPrefix: c.LogPrefix, ClientID: clientID, KeyFile: l.appKey(),
			Kind: cibox.RepoCaretakerKind(c.Repo), Days: *c.Days,
		})
	}
	return entries
}

// ensureRepos makes each product's and each caretaker entry's folders, copy and daemon's work clone, all as the daemon's
// user: a product's with its own read-only deploy key, an entry's over https with no credential. The daemon cannot run
// with no copy, so a copy that cannot be made fails the set-up. A landing makes a missing work clone; nothing else does,
// so an entry, which never lands, fails the set-up without its own. A plain trial box runs no daemon and makes none.
func (r *run) ensureRepos() error {
	if !r.lands() {
		return nil
	}
	for _, p := range r.box.Central.Products {
		if err := r.ensureRepo(p.Repo, r.box.ProductFolders(p), cibox.CloneURL(p.Repo), r.box.SSHCommandFor(r.box.RepoKey(p).Key), true); err != nil {
			return err
		}
	}
	for _, c := range r.box.Central.Caretakers {
		if err := r.ensureRepo(c.Repo, r.box.CaretakerFolders(c), cibox.PublicCloneURL(c.Repo), "", false); err != nil {
			return err
		}
	}
	return nil
}

func (r *run) ensureRepo(repo string, f cibox.ProductFolders, url, sshCommand string, lands bool) error {
	// A repository's tracked symlink could point at a file of the Factory's, which the daemon would then read as the
	// repository's: with core.symlinks=false git writes it as a plain file, at the clone and at every later checkout.
	const noLinks = "core.symlinks=false"
	ci := r.l.ci()
	base := path.Dir(f.Copy)
	if err := sh(r.h, "install", "-d", "-o", ci, "-g", ci, "-m", "0755",
		path.Dir(path.Dir(base)), path.Dir(base), base, f.Queue); err != nil {
		return err
	}
	if code, out := r.clone(url, f.Copy, sshCommand, noLinks); code != 0 {
		return fmt.Errorf("the copy of %s was not made: %s", repo, oneLine(out, 300))
	}
	if code, out := r.clone(url, f.Work, sshCommand, noLinks); code != 0 {
		if !lands {
			return fmt.Errorf("the work clone of %s was not made: %s", repo, oneLine(out, 300))
		}
		r.h.Say(fmt.Sprintf("provision: the landing clone %s was not made (%s); a landing makes it", f.Work, oneLine(out, 200)))
	}
	return nil
}

// refreshPool gives the box's pool file what the box file and this release now say of it, keeping the broker's place and
// the agent's key a start put there; true when it changed (the pool restarts). A box with no pool file waits for a start,
// a trial box keeps its short limits, and a file that cannot be read or made is said and the old one stays.
func (r *run) refreshPool(pinned bool) (bool, error) {
	if r.opt.Trial {
		return false, nil
	}
	old, found, err := read(r.h, r.l.poolConfig())
	if err != nil || !found {
		return false, err
	}
	if !pinned {
		r.h.Say("provision: the pool settings were not updated (the pinned pod-pool is not in place); the pool keeps the old file")
		return false, nil
	}
	current, err := readPool(string(old))
	var list computers.List
	if err == nil {
		list, err = computersCopy(r.h)
	}
	var text string
	if err == nil {
		text, err = r.box.RefreshedPool(current, list)
	}
	if err == nil {
		_, err = readPool(text)
	}
	if err != nil {
		r.h.Say(fmt.Sprintf("provision: the pool settings were not updated (%v); the pool keeps the old file", err))
		return false, nil
	}
	return r.putPool(string(old), text)
}
