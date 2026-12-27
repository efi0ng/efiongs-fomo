package setup

import (
	"fmt"
	"path"
	"slices"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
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

// centralReviewRepos are the box file's repositories for the review desk, each with its own deploy key where it has one.
func (l layout) centralReviewRepos(clientID string) []daemon.ReviewRepo {
	var repos []daemon.ReviewRepo
	for _, r := range l.Central.Review.Repos {
		repo := daemon.ReviewRepo{Name: r.Name, Config: r.Config, Template: r.Template, TemplateFrom: r.TemplateFrom, ClientID: clientID, KeyFile: l.appKey()}
		if k, ok := l.ReviewKey(r); ok {
			repo.DeployKeyFile, repo.SSHCommand = k.Key, l.SSHCommandFor(k.Key)
		}
		repos = append(repos, repo)
	}
	return repos
}

// caretakerCommand is the job of the product whose caretaker's kind is job: the daemon's user reads the target and the
// audit's settings from the product's copy when the job runs. The schedule adds the run's id and the card.
func (l layout) caretakerCommand(job string) []string {
	i := slices.IndexFunc(l.Central.Products, func(p cibox.Product) bool { return cibox.CaretakerKind(p) == job })
	p := l.Central.Products[i]
	c, f := p.Caretaker, l.ProductFolders(p)
	argv := []string{l.Program(programMapCaretaker), "run", "--dir", f.Queue, "--project", f.Copy, "--repo", cibox.CloneURL(p.Repo), "--session", c.Session,
		"--secrets", l.SecretsFile(), "--client-id-secret", c.ClientIDSecret, "--key-file-secret", c.KeyFileSecret,
		"--review", l.Program(programReview), "--pool-login", l.CredsDir(), "--deploy-key-file", l.RepoKey(p).Key, "--release-from", l.Folders.App}
	return withOptional(argv, [][2]string{{"--model-key-secret", c.ModelKeySecret}, {"--pod-cap-env", c.PodCapSetting}, {"--model-cap-env", c.ModelCapSetting}})
}

// ensureProducts makes each product's folders, its copy and the daemon's work clone, all as the daemon's user with the
// product's own read-only deploy key. The daemon cannot run a project with no copy, so a copy that cannot be made fails the set-up; a
// landing makes a missing work clone. A plain trial box has no deploy key and makes none.
func (r *run) ensureProducts() error {
	if !r.lands() {
		return nil
	}
	// A product's tracked symlink could point at a file of the Factory's, which the daemon would then read as the
	// product's: with core.symlinks=false git writes it as a plain file, at the clone and at every later checkout.
	const noLinks = "core.symlinks=false"
	ci := r.l.ci()
	for _, p := range r.box.Central.Products {
		f := r.box.ProductFolders(p)
		base := path.Dir(f.Copy)
		if err := sh(r.h, "install", "-d", "-o", ci, "-g", ci, "-m", "0755",
			path.Dir(path.Dir(base)), path.Dir(base), base, f.Queue); err != nil {
			return err
		}
		ssh := r.box.SSHCommandFor(r.box.RepoKey(p).Key)
		if code, out := r.clone(cibox.CloneURL(p.Repo), f.Copy, ssh, noLinks); code != 0 {
			return fmt.Errorf("the copy of %s was not made: %s", p.Repo, oneLine(out, 300))
		}
		if code, out := r.clone(cibox.CloneURL(p.Repo), f.Work, ssh, noLinks); code != 0 {
			r.h.Say(fmt.Sprintf("provision: the landing clone %s was not made (%s); a landing makes it", f.Work, oneLine(out, 200)))
		}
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
	var text string
	if err == nil {
		text, err = r.box.RefreshedPool(current)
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
